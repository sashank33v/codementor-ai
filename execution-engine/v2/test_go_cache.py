import unittest
from unittest.mock import patch
import lifecycle as lc

PIN = 'sha256:' + 'a'*64

class GoCacheTests(unittest.TestCase):
    def test_default_unchanged(self):
        with patch.object(lc,'GO_CACHE_IMAGE_ID',''):
            args=lc.args_for('go','compile','b'*32,128)
            i=args.index('--entrypoint')
            self.assertEqual(args[i+2],lc.LOCK['images']['go']['image'])
            self.assertEqual(args[i+4],lc.SCRIPTS['go','compile'])

    def test_opt_in_policy(self):
        with patch.object(lc,'GO_CACHE_IMAGE_ID',''):
            old=lc.args_for('go','compile','b'*32,128)
        with patch.object(lc,'GO_CACHE_IMAGE_ID',PIN):
            args=lc.args_for('go','compile','b'*32,128)
            i=args.index('--entrypoint')
            self.assertEqual(old[:i],args[:i])
            self.assertEqual(args[i+2],PIN)
            self.assertIn('cp -R /opt/codementor-cache /work/.cache',args[i+4])
            self.assertIn('iflag=fullblock',args[i+4])
            self.assertNotIn('head -c',args[i+4])
            run=lc.args_for('go','run','b'*32,128)
            self.assertEqual(run[run.index('--entrypoint')+2],PIN)
            self.assertNotIn('cp -R',run[run.index('--entrypoint')+4])
            self.assertIn('iflag=fullblock',run[run.index('--entrypoint')+4])

    def test_other_languages_unchanged(self):
        for lang in ('python','javascript'):
            with patch.object(lc,'GO_CACHE_IMAGE_ID',''):
                old=lc.args_for(lang,'run','b'*32,128)
            with patch.object(lc,'GO_CACHE_IMAGE_ID',PIN):
                self.assertEqual(old,lc.args_for(lang,'run','b'*32,128))

    def test_candidate_missing_fails_closed(self):
        w=lc.Worker()
        def docker(*args,**kwargs):
            if args[0]=='info': return b'{"runsc":{}}'
            if args[-1]==PIN: raise lc.EngineUnavailable('missing candidate')
            return b'linux/amd64'
        with patch.object(lc,'GO_CACHE_IMAGE_ID',PIN),patch.object(w,'docker',side_effect=docker):
            with self.assertRaises(lc.EngineUnavailable): w.ready()

    def test_candidate_identity_mismatch(self):
        w=lc.Worker()
        def docker(*args,**kwargs):
            if args[0]=='info': return b'{"runsc":{}}'
            if '{{.Id}}' in args: return b'sha256:wrong'
            return b'linux/amd64'
        with patch.object(lc,'GO_CACHE_IMAGE_ID',PIN),patch.object(w,'docker',side_effect=docker):
            with self.assertRaises(lc.EngineUnavailable): w.ready()

if __name__=='__main__': unittest.main()
