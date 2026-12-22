"""Run with python3 -m unittest discover -s deploy/demo (no root/systemd needed)."""
import io
from pathlib import Path
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import deploy


class TestDemo(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.site = Path(tmp.name)
        self.old = self.site / 'old'
        self.old.mkdir()
        (self.site / 'current').symlink_to(self.old)
        self.new = self.site / 'new'
        self.new.mkdir()
        site = patch.object(deploy, 'SITE', self.site)
        site.start()
        self.addCleanup(site.stop)

    def archive(self, extra=None):
        data = io.BytesIO()
        with tarfile.open(fileobj=data, mode='w') as archive:
            for name in ('MyMusicWebsite', 'Web/dist/index.html', 'Admin/dist/index.html'):
                member = tarfile.TarInfo(name)
                member.size = 1
                archive.addfile(member, io.BytesIO(b'x'))
            if extra:
                archive.addfile(extra)
        data.seek(0)
        return data

    def test_success(self):
        deploy.unpack(self.archive(), self.new)
        self.assertTrue((self.new / 'MyMusicWebsite').stat().st_mode & 0o100)
        with patch.object(deploy, 'restart'), patch.object(deploy, 'verify') as probe:
            deploy.activate(self.new, 'v1', '42')
            probe.assert_called_once_with('v1', self.new)
        self.assertEqual((self.site / 'current').resolve(), self.new)
        self.assertEqual((self.site / 'previous').resolve(), self.old)
        self.assertEqual((self.site / 'last-run').read_text(), '42')

    def test_rollback(self):
        with patch.object(deploy, 'restart') as restart, patch.object(deploy, 'verify', side_effect=[RuntimeError, None]):
            with self.assertRaises(RuntimeError):
                deploy.activate(self.new, 'v1', '42')
            self.assertEqual(restart.call_count, 2)
        self.assertEqual((self.site / 'current').resolve(), self.old)
        self.assertFalse((self.site / 'last-run').exists())

    def test_bad_path(self):
        with self.assertRaises(ValueError):
            deploy.unpack(self.archive(tarfile.TarInfo('Web/dist/../../escape')), self.new)

    def test_link(self):
        link = tarfile.TarInfo('Web/dist/assets')
        link.type = tarfile.SYMTYPE
        link.linkname = '/etc'
        with self.assertRaises(ValueError):
            deploy.unpack(self.archive(link), self.new)
