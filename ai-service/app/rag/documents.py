import re
from dataclasses import dataclass
from pathlib import Path
from zipfile import ZipFile
from xml.etree import ElementTree as ET

MAX_FILE = 5 * 1024 * 1024
MAX_TEXT = 250_000


@dataclass(frozen=True)
class Section:
    heading: str
    text: str
    location: str


@dataclass(frozen=True)
class Chunk:
    heading: str
    text: str
    location: str
    tokens: int


def markdown(text):
    sections = []
    heading, location, lines, fence = 'Introduction', '', [], None
    def flush():
        if ''.join(lines).strip():
            sections.append(Section(heading, ''.join(lines).strip(), location))
    for line in text.splitlines(keepends=True):
        mark = re.match(r'^\s*(`{3,}|~{3,})', line)
        if mark:
            if fence is None:
                fence = mark[1]
            elif mark[1][0] == fence[0] and len(mark[1]) >= len(fence):
                fence = None
        match = re.match(r'^#{1,6}\s+(.+?)\s*$', line) if fence is None and not mark else None
        if match:
            flush()
            heading = match[1].strip()[:300]
            location = ''  # Heading is metadata; don't invent a URL anchor.
            lines = []
        else:
            lines.append(line)
    flush()
    return sections


def parse(path):
    path = Path(path)
    if not path.is_file() or path.stat().st_size > MAX_FILE:
        raise ValueError('file missing or too large')
    ext = path.suffix.lower()
    if ext in {'.md', '.txt'}:
        text = path.read_text(encoding='utf-8')
        sections = markdown(text) if ext == '.md' else [Section('Text', text, '')]
    elif ext == '.pdf':
        from pypdf import PdfReader
        reader = PdfReader(path)
        if reader.is_encrypted or len(reader.pages) > 100:
            raise ValueError('encrypted or oversized PDF')
        sections = []
        total = 0
        for i, page in enumerate(reader.pages, 1):
            text = page.extract_text() or ''
            total += len(text)
            if total > MAX_TEXT:
                raise ValueError('extracted text exceeds budget')
            if text.strip():
                sections.append(Section(f'Page {i}', text, f'page={i}'))
    elif ext == '.docx':
        with ZipFile(path) as z:
            if sum(x.file_size for x in z.infolist()) > 20 * MAX_FILE:
                raise ValueError('expanded DOCX exceeds budget')
            data = z.read('word/document.xml')
            if len(data) > MAX_FILE or b'<!DOCTYPE' in data.upper() or b'<!ENTITY' in data.upper():
                raise ValueError('unsafe DOCX XML')
            root = ET.fromstring(data)
        ns = {'w': 'http://schemas.openxmlformats.org/wordprocessingml/2006/main'}
        lines = []
        for p in root.findall('.//w:p', ns):
            text = ''.join(t.text or '' for t in p.findall('.//w:t', ns))
            style = p.find('./w:pPr/w:pStyle', ns)
            value = style.get('{'+ns['w']+'}val', '') if style is not None else ''
            lines.append(('# ' if value.lower().startswith('heading') else '') + text)
        sections = markdown('\n\n'.join(lines))
    else:
        raise ValueError('supported formats: md, txt, pdf, docx')
    sections = [Section(s.heading, s.text.replace('\x00', '').strip(), s.location) for s in sections if s.text.strip()]
    if not sections or sum(len(s.text) for s in sections) > MAX_TEXT:
        raise ValueError('no extractable text or document too large')
    return sections


def chunk_sections(sections, count, limit=340, overlap=45):
    if not 0 <= overlap < limit // 2:
        raise ValueError('invalid overlap')
    output = []
    for section in sections:
        # Split at paragraph boundaries first; oversized paragraphs/lines use
        # character windows with token-aware bisection. Never silently truncate.
        prefix = section.heading[:120] + '\n'
        text = section.text
        pos = 0
        while pos < len(text):
            lo, hi = pos + 1, min(len(text), pos + 2400)
            best = pos
            while lo <= hi:
                mid = (lo + hi) // 2
                if count(prefix + text[pos:mid]) <= limit:
                    best = mid; lo = mid + 1
                else:
                    hi = mid - 1
            if best == pos:
                raise ValueError('cannot fit chunk')
            end = best
            if best < len(text):
                # Prefer natural boundaries in the last third of the window.
                lower = pos + (best-pos)*2//3
                for sep in ('\n\n', '\n', ' '):
                    split = text.rfind(sep, lower, best)
                    if split >= lower:
                        end = split + len(sep); break
            piece = text[pos:end].strip()
            if piece:
                value = prefix + piece
                n = count(value)
                if n > limit:
                    raise ValueError('chunk token budget violated')
                output.append(Chunk(section.heading, value, section.location, n))
                if len(output) > 512:
                    raise ValueError('too many chunks')
            if end == len(text):
                break
            next_pos = end
            while next_pos > pos + 1 and end-next_pos < 400 and count(text[next_pos-1:end]) <= overlap:
                next_pos -= 1
            # Avoid splitting a normal word at the overlap boundary where possible.
            while next_pos < end and next_pos > 0 and not text[next_pos-1].isspace() and not text[next_pos].isspace():
                next_pos += 1
            pos = max(pos + 1, next_pos)
    if not output:
        raise ValueError('no chunks')
    return output
