"""Fail-closed checks independent of the optional Rebrew installation."""

import base64
import hashlib
import os
from pathlib import Path
import re
import shutil
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch


class StockTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        temp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(temp.cleanup)
        base = Path(temp.name).resolve()
        bridge, package = base / "adapter", base / "original"
        (bridge / "rebrew").mkdir(parents=True)
        (package / "rebrew").mkdir(parents=True)
        shutil.copyfile(Path(__file__).with_name("stock.py"), bridge / "rebrew/__init__.py")
        (package / "rebrew/__init__.py").write_text('__version__ = "other"\n')
        sys.path[:0] = [str(bridge), str(package)]
        # Save the bridge's namespace while it delegates the import.
        import importlib.util
        spec = importlib.util.find_spec("rebrew")
        adapter = importlib.util.module_from_spec(spec)
        sys.modules["rebrew"] = adapter
        spec.loader.exec_module(adapter)
        cls.adapter = adapter
        cls.package = package

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name).resolve()
        (root / "rebrew-project.toml").touch()
        self.root = root
        self.stage = root / "stage"
        self.stage.mkdir()
        self.src = self.stage / "example.c"
        self.src.write_text("int example;\n")
        self.run_spec = SimpleNamespace(project_cwd=None, workdir=self.stage,
                                        mounts=[(str(root), str(root))])
        cache = SimpleNamespace(_SAFE_FLAG=re.compile("c"), _DEFINE=re.compile("[A-Z]+"),
                                _UNSAFE_TEXT=(), _ordinary_text=lambda _: True,
                                include_specs=lambda text: re.findall(r'#include "(.*?)"', text))
        mocks = patch.dict(sys.modules, {"rebrew.buildsys": SimpleNamespace(cmake_cache=cache)})
        mocks.start()
        self.addCleanup(mocks.stop)
        self.cache = cache

    def test_delegated_import(self):
        import rebrew
        self.assertEqual(Path(rebrew.__file__).parent, self.package / "rebrew")
        self.assertEqual(rebrew.__version__, "other")
        self.assertFalse(hasattr(rebrew, "_install"))

    def test_unknown_input_and_output_flags_stay_local(self):
        cmd = ["/usr/local/bin/cl", "/c", "example.c"]
        for flag in ["/link", "/Zi", "/Yc", "/FIforce.h", "/I/opt", "@flags.rsp",
                     "/Fofile.exe", "/Fo../escaped.obj", "/DHEADER=a.h", "other/part.c"]:
            with self.subTest(flag=flag), self.assertRaises(ValueError):
                self.adapter._layout(self.run_spec, cmd + [flag])
        out = self.stage / "example.obj"
        out.write_bytes(b"old")
        with self.assertRaises(ValueError):
            self.adapter._layout(self.run_spec, cmd)
        self.assertEqual(out.read_bytes(), b"old")
        out.unlink()
        self.run_spec.mounts.append((str(self.stage), "/alias"))
        with self.assertRaises(ValueError):
            self.adapter._layout(self.run_spec, cmd)

    def test_header_edits_ambiguity_and_symlinks(self):
        self.cache.include_specs = lambda text: [("quote", name) for name in
                                                  re.findall(r'#include "(.*?)"', text)]
        self.src.write_text('#include "answer.h"\n')
        header = self.root / "answer.h"
        header.write_text("#define ANSWER 42\n")

        def inputs():
            return self.adapter._inputs(self.run_spec, [self.root], [self.src])

        before = inputs()
        header.write_text("#define ANSWER 43\n")
        after = inputs()
        self.assertNotEqual(before[str(header)], after[str(header)])
        (self.stage / "ANSWER.H").touch()
        with self.assertRaises(ValueError):
            inputs()
        (self.stage / "ANSWER.H").unlink()
        header.write_text('#include "answer.h"\n')
        with self.assertRaises(ValueError):
            inputs()
        header.unlink()
        header.symlink_to(self.src)
        with self.assertRaises(ValueError):
            inputs()
        header.unlink()
        os.mkfifo(header)
        with self.assertRaises(ValueError):
            inputs()

    def test_publish_rolls_back_incomplete_batch(self):
        first, second = self.stage / "first.obj", self.stage / "second.obj"
        outputs = {"a": first, "b": second}
        obj = dict(data=base64.b64encode(b"obj").decode(), sha256=hashlib.sha256(b"obj").hexdigest())
        with self.assertRaises(ValueError):
            self.adapter._publish(outputs, {"a": obj})
        with self.assertRaises(ValueError):
            self.adapter._publish(outputs, {"a": obj, "b": dict(obj, sha256="broken")})
        self.assertEqual(list(self.stage.glob("*.obj")), [])
        second.write_bytes(b"racing writer")
        with self.assertRaises(FileExistsError):
            self.adapter._publish(outputs, {"a": obj, "b": obj})
        self.assertFalse(first.exists())
        self.assertEqual(second.read_bytes(), b"racing writer")
        second.unlink()
        self.adapter._publish(outputs, {"a": obj, "b": obj})
        self.assertEqual([first.read_bytes(), second.read_bytes()], [b"obj", b"obj"])


if __name__ == "__main__":
    unittest.main()
