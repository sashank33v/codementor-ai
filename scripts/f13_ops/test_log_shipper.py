import unittest
from log_shipper import sanitized, timestamp_ns, docker_time, select_rows
class LogTests(unittest.TestCase):
    def test_timestamp(self):
        s='2026-12-14T09:00:00.123456789Z'; self.assertEqual(docker_time(timestamp_ns(s)),s)
    def test_allowlist(self):
        text='{"event":"f13_http","method":"GET","route":"/api/v1/health","status":200,"duration_ms":1.5}'
        self.assertIsNotNone(sanitized(text)); self.assertIsNone(sanitized(text[:-1]+',"token":"secret"}')); self.assertIsNone(sanitized(text.replace('/api/v1/health','/?secret=abc')))
        self.assertEqual(len(select_rows('2026-12-14T09:00:00.000000001Z '+text+'\n2026-12-14T09:00:00Z invalid')),1)
    def test_invalid(self):
        self.assertIsNone(sanitized('[]')); self.assertIsNone(sanitized('not json'))
if __name__=='__main__': unittest.main()
