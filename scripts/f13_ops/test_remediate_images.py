import unittest
import remediate_images as r

class Tests(unittest.TestCase):
    def test_recipe(self):
        s=r.recipe('codementor-f13-security-base:example','apk','472:472')
        self.assertIn('RUN apk upgrade --no-cache',s)
        self.assertTrue(s.endswith('USER 472:472\n'))
        with self.assertRaises(ValueError): r.recipe('untrusted','apk','0')
        with self.assertRaises(ValueError): r.recipe('codementor-f13-security-base:x','apk','0\nRUN bad')
    def test_scan_identity(self):
        i='sha256:'+'a'*64
        v={'Severity':'CRITICAL','FixedVersion':''}
        d={'Metadata':{'ImageID':i},'Results':[{'Vulnerabilities':[v]}]}
        self.assertEqual(r.count(r.vulnerabilities(d,i))['critical'],1)
        with self.assertRaises(ValueError): r.vulnerabilities(d,'sha256:'+'b'*64)
        with self.assertRaises(ValueError): r.vulnerabilities({'Metadata':{'ImageID':i},'Results':[]},i)
    def test_metadata(self):
        self.assertTrue(r.metadata_matches({'Config':{'User':''}},{'Config':{'User':'0'}}))
        self.assertFalse(r.metadata_matches({'Config':{'User':'472'}},{'Config':{'User':'0'}}))
        self.assertFalse(r.metadata_matches({'Config':{'Cmd':['a']}},{'Config':{'Cmd':['b']}}))
if __name__=='__main__': unittest.main()
