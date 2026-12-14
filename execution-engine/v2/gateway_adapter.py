"""Adapter for the existing gateway's validated Piston-shaped internal request.
No service installation or public listener is performed here.
"""
from worker import LOCK
from lifecycle import Worker

RUNTIMES = {name: {'runtime': name, 'version': cfg['version']} for name, cfg in LOCK['images'].items()}

class Adapter:
    def __init__(self, worker=None):
        self.worker = worker if worker is not None else Worker()

    def __call__(self, path, payload=None):
        if path == '/runtimes' and payload is None:
            self.worker.ready()
            return [{'language': name, 'version': cfg['version']} for name, cfg in RUNTIMES.items()]
        if path != '/execute' or not isinstance(payload, dict):
            raise ValueError('unsupported operation')
        lang = payload['language']
        if lang not in RUNTIMES or payload['version'] != RUNTIMES[lang]['version']:
            raise ValueError('runtime mismatch')
        memory = payload['run_memory_limit']
        if type(memory) is not int or memory % (1024 * 1024):
            raise ValueError('invalid memory limit')
        return self.worker.execute(lang, payload['files'][0]['content'], payload['stdin'],
                                   payload['run_timeout'], memory // (1024 * 1024))
