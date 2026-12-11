import unittest

from scripts.release_manifest import manifest


class ReleaseManifestTest(unittest.TestCase):
    def test_promotes_only_a_candidate_of_the_same_version_repository_and_tree(self):
        candidate = manifest("v1.2.0-pre.2", "a", "tree", "owner/project", "candidate-run")
        released = manifest("v1.2.0", "b", "tree", "owner/project", "release-run", candidate)
        self.assertEqual(released["candidate"], candidate["candidate"])
        self.assertEqual(released["release"]["sha"], "b")
        for tag, tree, repo in [("v1.2.1", "tree", "owner/project"), ("v1.2.0", "other", "owner/project"),
                                ("v1.2.0", "tree", "another/project")]:
            with self.assertRaises(ValueError):
                manifest(tag, "b", tree, repo, "release-run", candidate)
