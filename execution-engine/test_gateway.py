import http.client
import json
import threading
import unittest
from gateway import Gateway, build_payload, decode

RUNTIMES = {"python": {"runtime":"python", "version":"3.12.0"}, "go": {"runtime":"go", "version":"1.16.2"}, "javascript": {"runtime":"javascript", "version":"20.11.1"}}
TOKEN = "ab" * 32
PAYLOAD = {"language":"python", "source_code":"print(42)", "stdin":"", "timeout_ms":5000, "memory_mb":256}

class GatewayTests(unittest.TestCase):
    def setUp(self):
        self.calls = []
        def upstream(path, payload=None):
            self.calls.append((path, payload))
            if path == "/runtimes":
                return [{"language":r["runtime"], "version":r["version"]} for r in RUNTIMES.values()]
            return {"language":"python","version":"3.12.0","run":{"code":0,"stdout":"42\n","stderr":"","signal":None,"status":None}}
        self.server = Gateway(("127.0.0.1",0), None, TOKEN, "127.0.0.1", RUNTIMES, upstream)
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
    def tearDown(self):
        self.server.shutdown(); self.server.server_close(); self.thread.join(2)
    def request(self, method, path, payload=None, token=TOKEN):
        conn = http.client.HTTPConnection("127.0.0.1",self.server.server_port,timeout=3)
        headers = {"Content-Type":"application/json"}
        if token: headers["Authorization"]="Bearer "+token
        try:
            conn.request(method,path, None if payload is None else json.dumps(payload),headers)
            res=conn.getresponse();return res.status,json.loads(res.read())
        finally:conn.close()
    def test_health_and_auth(self):
        self.assertEqual(self.request("GET","/health",token=None)[0],401)
        self.assertEqual(self.request("GET","/health")[0],200)
    def test_no_package_management(self):
        self.assertEqual(self.request("POST","/api/v2/packages",PAYLOAD)[0],404)
        self.assertFalse(self.calls)
    def test_execution(self):
        self.assertEqual(self.request("POST","/execute",PAYLOAD)[0],200)
        path,payload=self.calls[-1]
        self.assertEqual(path,"/execute");self.assertEqual(payload["files"][0]["name"],"main.py")
        self.assertEqual(payload["run_memory_limit"],256*1024*1024)
    def test_invalid_overrides(self):
        for field,value in (("memory_mb",-1),("timeout_ms",5001),("language","bash"),("source_code","x"*65537),("stdin","x"*16385),("timeout_ms",True),("files",[])):
            self.assertEqual(self.request("POST","/execute",{**PAYLOAD,field:value})[0],400)
        self.assertFalse(self.calls)
    def test_busy(self):
        self.server.jobs.acquire();self.server.jobs.acquire()
        try:self.assertEqual(self.request("POST","/execute",PAYLOAD)[0],429)
        finally:self.server.jobs.release();self.server.jobs.release()
    def test_duplicate_keys(self):
        with self.assertRaises(ValueError):decode(b'{"a":1,"a":2}')
    def test_failure(self):
        def broken(*args):raise RuntimeError("private diagnostic")
        self.server.call=broken
        status,body=self.request("POST","/execute",PAYLOAD)
        self.assertEqual(status,503);self.assertNotIn("private",str(body))

if __name__ == "__main__":unittest.main()
