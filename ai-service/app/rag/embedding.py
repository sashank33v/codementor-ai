import hashlib
import math
import os
import threading
from pathlib import Path

MODEL = 'BAAI/bge-small-en-v1.5'
REVISION = '5c38ec7c405ec4b44b94cc5a9bb96e735b38267a-cls-v1'
SHA256 = '828e1496d7fabb79cfa4dcd84fa38625c0d3d21da474a00f08db0f559940cf35'
PREFIX = 'Represent this sentence for searching relevant passages: '


def vector_literal(values):
    vals = [float(x) for x in values]
    if len(vals) != 384 or not all(math.isfinite(x) for x in vals) or sum(x*x for x in vals) <= 0:
        raise ValueError('invalid embedding')
    return '[' + ','.join(format(x, '.9g') for x in vals) + ']'


class Embedder:
    def __init__(self, directory=None):
        self.directory = Path(directory or os.getenv('RAG_MODEL_DIR', '/opt/codementor-rag'))
        self.lock = threading.RLock()
        self.session = None
        self.tokenizer = None

    def load(self):
        with self.lock:
            if self.session is not None:
                return
            import onnxruntime as ort
            from tokenizers import Tokenizer
            path = self.directory / 'model.onnx'
            with path.open('rb') as f:
                if hashlib.file_digest(f, 'sha256').hexdigest() != SHA256:
                    raise RuntimeError('embedding model integrity check failed')
            tokenizer = Tokenizer.from_file(str(self.directory / 'tokenizer.json'))
            tokenizer.no_truncation()
            tokenizer.no_padding()
            options = ort.SessionOptions()
            options.intra_op_num_threads = 2
            options.inter_op_num_threads = 1
            session = ort.InferenceSession(str(path), sess_options=options, providers=['CPUExecutionProvider'])
            self.tokenizer = tokenizer
            self.session = session

    def count(self, text):
        self.load()
        with self.lock:
            return len(self.tokenizer.encode(text, add_special_tokens=False).ids)

    def embed(self, texts, query=False):
        import numpy as np
        self.load()
        result = []
        with self.lock:
            for text in texts:
                encoded = self.tokenizer.encode((PREFIX if query else '') + text)
                if not 0 < len(encoded.ids) <= 512:
                    raise ValueError('embedding input exceeds token budget')
                mapping = {'input_ids': encoded.ids, 'attention_mask': encoded.attention_mask, 'token_type_ids': encoded.type_ids}
                inputs = {x.name: np.asarray([mapping[x.name]], dtype=np.int64) for x in self.session.get_inputs()}
                hidden = self.session.run(None, inputs)[0]
                if hidden.ndim != 3 or hidden.shape[2] != 384:
                    raise RuntimeError('unexpected embedding model output')
                v = hidden[0, 0, :].astype(np.float64)
                norm = np.linalg.norm(v)
                if not np.isfinite(norm) or norm <= 0:
                    raise RuntimeError('invalid model output')
                result.append(vector_literal(v / norm))
        return result
