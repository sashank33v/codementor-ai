import socket
import sys
import threading
import unittest
from private_backend_e2e import Relay

class RelayTests(unittest.TestCase):
    def test_binary_roundtrip(self):
        # Local stand-in for multipass: byte stream is forwarded unchanged.
        cmd=lambda:[sys.executable,'-u','-c','import os; d=os.read(0,65536); os.write(1,d)']
        relay=Relay(cmd)
        thread=threading.Thread(target=relay.serve_forever,daemon=True)
        thread.start()
        try:
            with socket.create_connection(relay.server_address,timeout=3) as s:
                s.settimeout(5)
                data=b'\x00\xffTLS\r\n\x01'*12
                s.sendall(data)
                s.shutdown(socket.SHUT_WR)
                result=b''
                while True:
                    block=s.recv(4096)
                    if not block: break
                    result+=block
                self.assertEqual(result,data)
        finally:
            relay.shutdown(); relay.close_children(); relay.server_close(); thread.join(timeout=3)
