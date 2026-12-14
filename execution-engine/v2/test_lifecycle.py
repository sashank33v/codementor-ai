import sys
import time
import unittest
from unittest.mock import patch
from lifecycle import (Worker, args_for, frame, capture_bounded, stage, safe_text, EngineUnavailable, Capture)
from gateway_adapter import Adapter, RUNTIMES

class LifecycleTests(unittest.TestCase):
    def test_frame_binary(self):
        self.assertEqual(frame(b'a\x00\nb', b' input\n'), b'4\na\x00\nb input\n')

    def test_fixed_shell_and_isolation(self):
        for lang, phase in [('python','run'),('javascript','run'),('go','compile'),('go','run')]:
            args = args_for(lang, phase, 'a'*32, 128)
            for flag in ['--runtime=runsc','--network=none','--read-only','--cap-drop=ALL','--user=65532:65532','--pull=never']:
                self.assertIn(flag,args)
            self.assertEqual(args[args.index('--entrypoint')+1], '/bin/sh')
            self.assertNotIn('--privileged',args)

    def test_compile_tmpfs_limits(self):
        compile_args = args_for('go', 'compile', 'a'*32, 128)
        self.assertIn(
            '/tmp:rw,noexec,nosuid,nodev,size=256m,mode=1777',
            compile_args
        )
        for lang in ('python', 'go', 'javascript'):
            run_args = args_for(lang, 'run', 'a'*32, 128)
            self.assertIn(
                '/tmp:rw,noexec,nosuid,nodev,size=32m,mode=1777',
                run_args
            )

    def test_capture_input_output(self):
        result = capture_bounded([sys.executable, '-c', 'import sys; sys.stdout.buffer.write(sys.stdin.buffer.read()); sys.stderr.write("error")'], b'a'*90000, time.monotonic()+5, 100000, 100)
        self.assertEqual(result.stdout, b'a'*90000)
        self.assertEqual(result.stderr,b'error')
        self.assertIsNone(result.reason)

    def test_capture_output_limit(self):
        result = capture_bounded([sys.executable,'-c','import sys; sys.stdout.buffer.write(b"x"*50000)'], b'', time.monotonic()+5, 1024, 1024)
        self.assertEqual(result.reason,'OL'); self.assertEqual(len(result.stdout),1024)

    def test_capture_stderr_limit(self):
        result = capture_bounded([sys.executable,'-c','import sys; sys.stderr.buffer.write(b"x"*50000)'], b'', time.monotonic()+5, 1024, 1024)
        self.assertEqual(result.reason,'OL'); self.assertEqual(len(result.stderr),1024)

    def test_capture_timeout(self):
        result = capture_bounded([sys.executable,'-c','import time; time.sleep(10)'], b'', time.monotonic()+.1, 1024, 1024)
        self.assertEqual(result.reason,'TO')

    def test_utf8_bound(self):
        self.assertLessEqual(len(safe_text(b'\xff'*16384).encode()),16384)

    def test_go_two_phases(self):
        w=Worker()
        with patch.object(w,'phase', side_effect=[(stage('OK',code=0), b'\x7fELFdata'),(stage('OK',b'42',code=0),b'')]) as phase:
            result=w.execute('go','package main','input',5000,128)
            self.assertEqual(result['run']['stdout'],'42')
            self.assertEqual(phase.call_args_list[1].args[3],b'\x7fELFdata')
            self.assertEqual(phase.call_args_list[1].args[4],b'input')

    def test_go_compile_failure_stops(self):
        w=Worker()
        with patch.object(w,'phase', return_value=(stage('RE',code=1), b'')) as phase:
            result=w.execute('go','bad','',5000,128)
            self.assertNotIn('run',result); self.assertEqual(phase.call_count,1)

    def test_cleanup_on_timeout(self):
        w=Worker()
        with patch.object(w,'docker',side_effect=[b'a'*64,b'']) as docker, patch('lifecycle.capture_bounded',return_value=Capture(b'',b'','TO',-9)):
            result,_=w.phase('python','run','b'*32,b'print(1)',b'',100,128)
            self.assertEqual(result['status'],'TO')
            self.assertEqual(docker.call_args_list[-1].args,('rm','-f','a'*64))

    def test_cleanup_failure_quarantines(self):
        w=Worker()
        with patch.object(w,'docker',side_effect=[b'a'*64,EngineUnavailable()]), patch('lifecycle.capture_bounded',return_value=Capture(b'',b'','TO',-9)):
            with self.assertRaises(EngineUnavailable): w.phase('python','run','b'*32,b'print(1)',b'',100,128)
        self.assertTrue(w.broken.is_set())
        with self.assertRaises(EngineUnavailable): w.execute('python','print(1)','',100,128)

    def test_adapter_contract(self):
        from unittest.mock import Mock
        worker=Mock(); adapter=Adapter(worker)
        self.assertEqual(len(adapter('/runtimes')),3)
        worker.ready.assert_called_once()
        adapter('/execute',{'language':'python','version':RUNTIMES['python']['version'],'files':[{'content':'print(1)'}],'stdin':'','run_timeout':5000,'run_memory_limit':128*1024*1024})
        worker.execute.assert_called_once_with('python','print(1)','',5000,128)
        with self.assertRaises(ValueError): adapter('/packages')

if __name__=='__main__': unittest.main()
