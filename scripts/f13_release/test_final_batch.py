import os, json, tempfile, unittest, subprocess
from pathlib import Path
from unittest.mock import patch
import run
import apply_batch
class Tests(unittest.TestCase):
    def test_scan_identity_and_findings(self):
        d={'Metadata':{'ImageID':run.BE},'Results':[{'Target':'os','Vulnerabilities':[{'Severity':'HIGH','VulnerabilityID':'CVE-test','PkgName':'pkg','FixedVersion':'2'}]}]}
        self.assertEqual(run.scan_findings(d,run.BE)[0]['fixed'],'2')
        with self.assertRaises(run.Blocked):run.scan_findings(d,run.AI)
        with self.assertRaises(run.Blocked):run.scan_findings({'Metadata':{'ImageID':run.BE},'Results':[]},run.BE)
    def test_clean_scan(self):
        self.assertEqual(run.scan_findings({'Metadata':{'ImageID':run.BE},'Results':[{'Vulnerabilities':[]}]},run.BE),[])
    def test_permissions(self):
        with tempfile.TemporaryDirectory() as t:
            p=Path(t)/'app';p.mkdir(mode=0o700);f=p/'x.py';f.write_text('x=1');f.chmod(0o600)
            run.normalize(p);self.assertEqual(p.stat().st_mode&0o777,0o755);self.assertEqual(f.stat().st_mode&0o777,0o644)
            (p/'link').symlink_to(f)
            with self.assertRaises(run.Blocked):run.normalize(p)
    def test_extract_source_and_env_rejection(self):
        with tempfile.TemporaryDirectory() as t:
            r=Path(t)/'repo';r.mkdir();subprocess.run(['git','init','-q',str(r)],check=True)
            (r/'frontend').mkdir();(r/'frontend'/'a').write_text('sample')
            subprocess.run(['git','-C',str(r),'add','frontend'],check=True)
            subprocess.run(['git','-C',str(r),'-c','user.name=test','-c','user.email=test@example.invalid','commit','-qm','test'],check=True)
            run.extract_git(r,'HEAD',['frontend'],Path(t)/'ok');self.assertEqual((Path(t)/'ok/frontend/a').read_text(),'sample')
            (r/'frontend/.env').write_text('dummy=not-a-secret');subprocess.run(['git','-C',str(r),'add','frontend/.env'],check=True);subprocess.run(['git','-C',str(r),'-c','user.name=test','-c','user.email=test@example.invalid','commit','-qm','fixture'],check=True)
            with self.assertRaises(run.Blocked):run.extract_git(r,'HEAD',['frontend'],Path(t)/'bad')
    def test_additive_install_and_conflict(self):
        with tempfile.TemporaryDirectory() as t:
            p=Path(t);(p/'backend').mkdir();(p/'backend/go.mod').touch();(p/'frontend').mkdir();(p/'frontend/package.json').touch();target=apply_batch.install(p)
            self.assertTrue((target/'recipes/postgres.Dockerfile').is_file());apply_batch.install(p)
            (target/'run.py').write_text('conflict')
            with self.assertRaises(SystemExit):apply_batch.install(p)
if __name__=='__main__':unittest.main()
