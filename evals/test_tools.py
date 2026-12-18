"""The readers of tools.py that need no forma program: the manifests of a
graph folder and the files they list."""
import json
import os
import shutil
import tempfile
import unittest

from . import tools


class Manifests(unittest.TestCase):
    def setUp(self):
        self.project = tempfile.mkdtemp(prefix="forma-evals-tools-")
        self.addCleanup(shutil.rmtree, self.project, ignore_errors=True)
        self.graph = os.path.join(self.project, "graph")
        os.makedirs(self.graph)

    def node(self, folder, data=None, **files):
        """Write graph/<folder>/node.json (when data is given) and the files
        of the folder, by path."""
        path = os.path.join(self.graph, folder)
        os.makedirs(path)
        if data is not None:
            with open(os.path.join(path, "node.json"), "w", encoding="utf-8") as f:
                json.dump(data, f)
        for name, text in files.items():
            os.makedirs(os.path.dirname(os.path.join(path, name)), exist_ok=True)
            with open(os.path.join(path, name), "w", encoding="utf-8") as f:
                f.write(text)

    def test_manifest_of_a_node(self):
        self.node("SYS-1", {"id": "SYS-1", "name": "app"})
        self.assertEqual({"id": "SYS-1", "name": "app"}, tools.manifest(self.project, "SYS-1"))

    def test_manifest_of_a_folder_with_no_node_json_is_none(self):
        self.node("SYS-1")
        self.assertIsNone(tools.manifest(self.project, "SYS-1"))
        self.assertIsNone(tools.manifest(self.project, "SYS-2"))

    def test_manifests_are_every_node_folder_by_folder_name(self):
        self.node("SYS-1", {"id": "SYS-1"})
        self.node("LIB-2", {"id": "LIB-2"})
        self.assertEqual(["LIB-2", "SYS-1"], list(tools.manifests(self.project)))

    def test_manifests_skip_dot_names_and_folders_with_no_manifest(self):
        self.node("SYS-1", {"id": "SYS-1"})
        self.node(".scratch", {"id": "SYS-hidden"})
        self.node("notes")
        with open(os.path.join(self.graph, "placement.json"), "w", encoding="utf-8") as f:
            f.write("{}")
        self.assertEqual({"SYS-1": {"id": "SYS-1"}}, tools.manifests(self.project))

    def test_manifests_of_a_project_with_no_graph_are_none(self):
        self.assertEqual({}, tools.manifests(os.path.join(self.project, "nowhere")))

    def test_listed_files_are_read_by_the_path_the_manifest_lists(self):
        self.node("SYS-1", {"id": "SYS-1", "files": [
            {"path": "text.md", "type": "prose"}, {"path": "notes/a.mmd", "type": "diagram"}]},
            **{"text.md": "the background\n", "notes/a.mmd": "graph TD\n"})
        self.assertEqual({"text.md": "the background\n", "notes/a.mmd": "graph TD\n"},
                         tools.listed_files(self.project, "SYS-1"))

    def test_listed_files_leave_out_an_unlisted_file_and_a_missing_one(self):
        self.node("SYS-1", {"id": "SYS-1", "files": [
            {"path": "text.md", "type": "prose"}, {"path": "gone.md", "type": "prose"}]},
            **{"text.md": "kept", "stray.md": "not listed"})
        self.assertEqual({"text.md": "kept"}, tools.listed_files(self.project, "SYS-1"))

    def test_listed_files_of_a_node_with_no_manifest_or_no_files(self):
        self.node("SYS-1", {"id": "SYS-1"}, **{"stray.md": "x"})
        self.node("SYS-2")
        self.assertEqual({}, tools.listed_files(self.project, "SYS-1"))
        self.assertEqual({}, tools.listed_files(self.project, "SYS-2"))
        self.assertEqual({}, tools.listed_files(self.project, "SYS-3"))


if __name__ == "__main__":
    unittest.main()
