import unittest
from unittest.mock import patch
import lifecycle as lc

PINS={'python':'sha256:'+'a'*64,'javascript':'sha256:'+'b'*64}
class RuntimePins(unittest.TestCase):
    def test_policy(self):
        for lang,pin in PINS.items():
            with patch.object(lc,'RUNTIME_IMAGE_IDS',{}):
                old=lc.args_for(lang,'run','c'*32,256)
            with patch.object(lc,'RUNTIME_IMAGE_IDS',PINS):
                new=lc.args_for(lang,'run','c'*32,256)
            i=old.index('--entrypoint')
            self.assertEqual(old[:i],new[:i]); self.assertEqual(new[i+2],pin)
            self.assertIn('iflag=fullblock',new[i+4]); self.assertNotIn('head -c',new[i+4])
    def test_go_unchanged(self):
        with patch.object(lc,'RUNTIME_IMAGE_IDS',{}): old=lc.args_for('go','compile','c'*32,256)
        with patch.object(lc,'RUNTIME_IMAGE_IDS',PINS): self.assertEqual(old,lc.args_for('go','compile','c'*32,256))
    def test_identity_mismatch(self):
        def docker(*args,**kw):
            if args[0]=='info': return b'{"runsc":{}}'
            if '{{.Id}}' in args: return b'wrong'
            return b'linux/amd64'
        w=lc.Worker()
        with patch.object(lc,'RUNTIME_IMAGE_IDS',PINS),patch.object(w,'docker',side_effect=docker):
            with self.assertRaises(lc.EngineUnavailable): w.ready()
    def test_missing(self):
        def docker(*args,**kw):
            if args[0]=='info': return b'{"runsc":{}}'
            if args[-1] in PINS.values(): raise lc.EngineUnavailable('missing')
            return b'linux/amd64'
        w=lc.Worker()
        with patch.object(lc,'RUNTIME_IMAGE_IDS',PINS),patch.object(w,'docker',side_effect=docker):
            with self.assertRaises(lc.EngineUnavailable): w.ready()
