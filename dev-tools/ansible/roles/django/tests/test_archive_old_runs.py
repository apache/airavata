#
#
# Licensed to the Apache Software Foundation (ASF) under one
# or more contributor license agreements.  See the NOTICE file
# distributed with this work for additional information
# regarding copyright ownership.  The ASF licenses this file
# to you under the Apache License, Version 2.0 (the
# "License"); you may not use this file except in compliance
# with the License.  You may obtain a copy of the License at
#
#   http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing,
# software distributed under the License is distributed on an
# "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
# KIND, either express or implied.  See the License for the
# specific language governing permissions and limitations
# under the License.
#
"""Run with: python3 -m unittest roles/django/tests/test_archive_old_runs.py (needs GNU tar and zstd)"""
import importlib.machinery
import importlib.util
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

loader = importlib.machinery.SourceFileLoader("archive_old_runs", os.fspath(Path(__file__).parent.parent / "files" / "archive-old-runs"))
script = importlib.util.module_from_spec(importlib.util.spec_from_loader(loader.name, loader))
loader.exec_module(script)

ROOT, OLD, BEFORE, NEW = "/data", 1000, 2000, 3000
RUN = "g/alice/p/-run with 'quotes'"
ODD = "ARCHIVE/-odd name\n.txt"


class Killed(BaseException):
    pass


class ArchiveOldRunsTestCase(unittest.TestCase):

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(os.path.realpath(directory.name))
        self.live, self.archive, self.holding = root / "live", root / "archive", root / ".archiving"
        self.live.mkdir()
        self.archive.mkdir()
        self.storage = self.new_storage()

    def new_storage(self):
        return script.Storage(os.fspath(self.live), os.fspath(self.archive), os.fspath(self.holding), os.getgid())

    def create(self, run, changed=OLD):
        folder = self.live / run
        (folder / "ARCHIVE").mkdir(parents=True)
        (folder / ODD).write_text(run)
        (folder / "link").symlink_to("/missing")
        os.utime(folder, (changed, changed))
        return folder

    def due(self, *runs):
        return self.storage.find_due([(f"{ROOT}/{run}", submitted) for run, submitted in runs], ROOT, BEFORE)

    def assert_live(self, run=RUN):
        self.assertEqual((self.live / run / ODD).read_text(), run)
        self.assertTrue((self.live / run / "link").is_symlink())
        self.assertEqual([path for path in self.archive.rglob("*") if path.is_file()], [])
        self.assertFalse((self.holding / "run").exists())

    def assert_archived(self, run=RUN):
        self.assertEqual(os.listdir(self.live / run), [])
        self.assertEqual([path for path in self.archive.rglob("*") if path.is_file()], [self.archive / f"{run}.tar.zst"])
        self.assertFalse((self.holding / "run").exists())

    def on_tar(self, option, action):
        """Runs the action before tar does that step."""
        tar = script.tar

        def act_then_tar(*arguments):
            if arguments[0] == option:
                action()
            return tar(*arguments)

        return mock.patch.object(script, "tar", act_then_tar)

    def test_finds_only_old_recorded_runs(self):
        for name in ("old", "new", "both", "unrecorded", "touched"):
            self.create(f"g/alice/p/{name}", NEW if name == "touched" else OLD)
        self.create("g/Shared/p/run")
        (self.live / "alias").symlink_to(self.live / "g")
        (self.live / "g/alice/p/link").symlink_to(self.live / "g/alice/p/unrecorded")
        os.utime(self.live / "g/alice/p", (OLD, OLD))
        self.assertEqual(self.due(("g/alice/p/old/", OLD), ("g//alice/p/new", NEW), ("alias/alice/p/both", NEW), ("g/alice/p/both", OLD),
                                  ("g/alice/p/gone", OLD), ("g/alice/p/link", OLD), ("g/alice/p", OLD), ("g/alice/p/touched", OLD), ("g/Shared/p/run", OLD),
                                  ("../outside/a/b/c", OLD)),
                         ["g/alice/p/old"])

    def test_keeps_runs_inside_one_another(self):
        self.create("g/alice/p/outer/x/inner")
        os.utime(self.live / "g/alice/p/outer", (OLD, OLD))
        self.assertEqual(self.due(("g/alice/p/outer", OLD), ("g/alice/p/outer/x/inner", OLD)), [])

    def test_moves_a_run_and_brings_it_back(self):
        self.create(RUN)
        self.storage.archive_run(RUN)
        self.assert_archived()
        os.utime(self.live / RUN, (OLD, OLD))
        self.assertEqual(self.due((RUN, OLD)), [])
        self.storage.restore_run(RUN)
        self.assert_live()
        self.assertEqual(self.due((RUN, OLD)), [])

    def test_restores_a_run_whose_project_is_gone(self):
        folder = self.create(RUN)
        self.storage.archive_run(RUN)
        folder.rmdir()
        folder.parent.rmdir()
        self.storage.restore_run(RUN)
        self.assert_live()

    def test_does_not_restore_over_files(self):
        folder = self.create(RUN)
        self.storage.archive_run(RUN)
        (folder / "new").write_text("new")
        with self.assertRaises(OSError):
            self.storage.restore_run(RUN)
        self.assertEqual(os.listdir(folder), ["new"])
        self.assertTrue((self.archive / f"{RUN}.tar.zst").exists())

    def test_keeps_a_run_that_changes_meanwhile(self):
        for change in (lambda: (self.holding / "run" / "added").write_text("late"),
                       lambda: (self.holding / "run" / "added").write_text("changed")):
            if not (self.live / RUN).exists():
                self.create(RUN)
            with self.on_tar("-df", change), self.assertRaises((OSError, subprocess.CalledProcessError)):
                self.storage.archive_run(RUN)
            self.assert_live()
            self.assertTrue((self.live / RUN / "added").exists())

    def test_follows_no_link_above_or_at_the_run(self):
        self.create("g/bob/p/run")
        (self.live / "g/alice").mkdir()
        (self.live / "g/alice/p").symlink_to(self.live / "g/bob/p")
        (self.live / "g/bob/q").mkdir()
        (self.live / "g/bob/q/run").symlink_to(self.live / "g/bob/p/run")
        for run in ("g/alice/p/run", "g/bob/q/run"):
            with self.assertRaises(OSError):
                self.storage.archive_run(run)
        self.assertTrue((self.live / "g/bob/q/run").is_symlink())
        self.assert_live("g/bob/p/run")

    def test_recovers_after_it_was_killed(self):
        def kill():
            raise Killed

        nothing = mock.patch.object(script.Storage, "put_back", lambda *_: None)
        self.create(RUN)
        with nothing, self.on_tar("-df", kill), self.assertRaises(Killed):
            self.storage.archive_run(RUN)
        self.assertFalse((self.live / RUN).exists())
        self.storage.recover()
        self.assert_live()

        with mock.patch.object(script.Storage, "delete_held", side_effect=Killed), self.assertRaises(Killed):
            self.storage.archive_run(RUN)
        self.storage.recover()
        self.assert_archived()

        with mock.patch.object(script.Storage, "delete_held"), self.on_tar("-df", kill), self.assertRaises(Killed):
            self.storage.restore_run(RUN)
        self.storage.recover()
        self.assert_archived()

    def test_deletes_deep_folders_and_keeps_holes(self):
        folder = self.create(RUN)
        with open(folder / "sparse", "w") as file:
            file.truncate(10 ** 9)
        subprocess.run(["python3", "-c", "import os\nfor _ in range(1100): os.mkdir('d'); os.chdir('d')"], cwd=folder, check=True)
        os.utime(folder, (OLD, OLD))
        self.storage.archive_run(RUN)
        self.assert_archived()
        self.storage.restore_run(RUN)
        self.assertLess((folder / "sparse").stat().st_blocks * 512, 10 ** 6)
        subprocess.run(["rm", "-rf", folder], check=True)

    def run_main(self, runs, *arguments):
        settings = self.live.parent / "settings.ini"
        settings.write_text(f"[archive]\ndatabase = none\nrecorded = {ROOT}\nlive_disk = {self.holding.parent}\nlive = {self.live}\n"
                            f"archive_disk = {self.archive}\narchive = {self.archive}\ngroup = {os.getgid()}\nmax_age_days = 365\n")
        with mock.patch.multiple(script, CONFIG=settings, LOCK=settings.parent / "lock", MIN_FREE_BYTES=self.min_free,
                                 read_runs=lambda _: [(f"{ROOT}/{run}", OLD) for run in runs]), \
                mock.patch("os.path.ismount", lambda path: path != self.unmounted), \
                mock.patch("sys.argv", ["archive-old-runs", *arguments]), \
                mock.patch("shutil.chown"):
            script.main()

    min_free = 0
    unmounted = None

    def test_command(self):
        self.create(RUN)
        self.unmounted = os.fspath(self.archive)
        with self.assertRaises(SystemExit):
            self.run_main([RUN])
        self.unmounted, self.min_free = None, 10 ** 18
        with self.assertRaises(SystemExit):
            self.run_main([RUN])
        self.min_free = 0
        self.run_main([RUN], "--dry-run")
        self.assert_live()
        self.run_main([RUN])
        self.assert_archived()
        self.run_main([], "--restore", RUN)
        self.assert_live()

    def test_never_mixes_runs_when_one_cannot_go_back(self):
        last = "g/alice/p/last"
        self.create(RUN)
        self.create(last)

        def take_its_place():
            (self.live / RUN).mkdir()
            (self.live / RUN / "new").write_text("new")
            (self.holding / "run" / "late").write_text("late")

        with self.on_tar("-df", take_its_place), self.assertRaises(SystemExit):
            self.run_main([RUN, last])
        self.assertEqual((self.holding / "path").read_text(), RUN)
        with self.assertRaises(OSError):
            self.run_main([RUN, last])
        self.assertEqual((self.live / last / ODD).read_text(), last)
        (self.live / RUN / "new").unlink()
        self.run_main([])
        self.assert_live()


if __name__ == "__main__":
    unittest.main()
