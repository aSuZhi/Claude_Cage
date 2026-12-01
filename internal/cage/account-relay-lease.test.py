"""Exercise the production lease across a virtual 90-second interval with real loopback listeners."""
import asyncio
import contextlib
import importlib.util
import io
import os
from pathlib import Path
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import patch


class RelayLeaseTest(unittest.IsolatedAsyncioTestCase):
    async def test_ssh_eof_owns_every_listener(self):
        spec = importlib.util.spec_from_file_location("account_relay", Path(__file__).with_name("account-relay.py"))
        relay = importlib.util.module_from_spec(spec)
        with patch.object(sys, "argv", ["relay", "upstream", "browser", "tools", "18962"]):
            spec.loader.exec_module(relay)
        loop = asyncio.get_running_loop()
        listen = asyncio.start_server
        endpoints = {}
        registered = asyncio.Event()
        udp_endpoint = []
        eof_reader, eof_writer = os.pipe()
        self.addCleanup(os.close, eof_reader)

        async def echo(reader, writer):
            writer.write(await reader.readexactly(1))
            await writer.drain()
            writer.close()

        async def local_listener(handler, *address):
            server = await listen(handler, "127.0.0.1", 0)
            endpoints[address[-1]] = server
            return server

        datagram = loop.create_datagram_endpoint

        async def local_datagram(protocol, **_):
            result = await datagram(protocol, local_addr=("127.0.0.1", 0))
            udp_endpoint.append(result[0])
            return result

        def add_reader(fd, callback):
            self.assertEqual(fd, 0)
            self.notify_controller = callback
            registered.set()

        def inaccessible(path, *args, **kwargs):
            if str(path) == "/proc/self/ns/net":
                return SimpleNamespace(st_ino=47011)
            if str(path) == f"/proc/{foreign_pid}/ns/net":
                raise PermissionError("cross-UID procfs")
            return real_stat(path, *args, **kwargs)

        clock, real_stat, real_read = loop.time, os.stat, os.read
        real_listdir, foreign_pid = os.listdir, os.getpid() + 1
        offset = 0
        with contextlib.ExitStack() as mocks:
            for handler in ("browser_connect", "dns_tcp", "tcp", "host_tools"):
                mocks.enter_context(patch.object(relay, handler, echo))
            mocks.enter_context(patch.object(loop, "time", lambda: clock() + offset))
            mocks.enter_context(patch.object(loop, "create_datagram_endpoint", local_datagram))
            mocks.enter_context(patch.object(loop, "add_reader", add_reader))
            mocks.enter_context(patch.object(loop, "remove_reader"))
            mocks.enter_context(patch.object(asyncio, "start_server", local_listener))
            mocks.enter_context(patch.object(asyncio, "start_unix_server", local_listener, create=True))
            mocks.enter_context(patch.object(os, "chmod"))
            mocks.enter_context(patch.object(os, "stat", inaccessible))
            mocks.enter_context(patch.object(os, "listdir", lambda p: [str(foreign_pid)] if p == "/proc" else real_listdir(p)))
            mocks.enter_context(patch.object(os, "read", lambda fd, n: real_read(eof_reader if fd == 0 else fd, n)))
            mocks.enter_context(contextlib.redirect_stdout(io.StringIO()))
            task = asyncio.create_task(relay.main())
            try:
                await asyncio.wait_for(registered.wait(), 3)
                offset = 95
                await asyncio.sleep(0)
                self.assertEqual(set(endpoints), {"browser", 53, 15301, 18962})
                for server in endpoints.values():
                    addr = server.sockets[0].getsockname()
                    r, w = await asyncio.open_connection(*addr)
                    w.write(b"x")
                    await w.drain()
                    self.assertEqual(await asyncio.wait_for(r.read(1), 2), b"x")
                    w.close()
                    await w.wait_closed()
                waiting, peer = await asyncio.open_connection(*addr)
                await asyncio.sleep(0)
                self.assertFalse(task.done())
            finally:
                os.close(eof_writer)
                if registered.is_set():
                    self.notify_controller()
                await asyncio.wait_for(task, 3)
            self.assertTrue(all(not s.is_serving() for s in endpoints.values()))
            self.assertTrue(udp_endpoint[0].is_closing())
            self.assertEqual(await asyncio.wait_for(waiting.read(), 1), b"")
            peer.close()
            await peer.wait_closed()


if __name__ == "__main__":
    unittest.main()
