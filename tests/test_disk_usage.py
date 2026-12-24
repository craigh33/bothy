from contextlib import redirect_stdout
from io import StringIO
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from scripts import disk_usage


def pod(name="postgres-123", container_id="containerd://old"):
    return {
        "metadata": {"name": name, "uid": "pod-id"},
        "status": {"containerStatuses": [
            {"name": "sidecar", "state": {"running": {}}, "containerID": "other"},
            {"name": "postgres", "state": {"running": {}}, "containerID": container_id},
        ]},
    }


READING = """41 22 0:93 / / rw - overlay overlay rw
52 22 254:0 /postgres-data /var/lib/postgresql/data rw - ext4 /dev/vda rw
IO_STAT
8:0 wbytes=88888 rbytes=2222
254:0 rbytes=333 wbytes=23456789 wios=5
"""


class DiskUsageTest(unittest.TestCase):
    def test_measures_allocated_blocks_of_sparse_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "rootfs.ext4"
            with path.open("wb") as image:
                image.truncate(2 * disk_usage.GB)
                image.write(b"data")
            measured = disk_usage.allocated_bytes(Path(tmp))
            self.assertGreater(measured, 0)
            self.assertLess(measured, disk_usage.GB)
            self.assertIsNone(disk_usage.allocated_bytes(Path(tmp) / "missing"))

    def test_totals_selected_cluster_nodes_registry_and_builder_only(self):
        root = Path("/active/apple data")
        clusters = [
            {"id": "other", "configuration": {"nodes": [{"name": "other"}]}},
            {"id": "dev", "configuration": {"nodes": [{"name": "dev"}, {"name": "worker"}]}},
        ]
        sizes = {"dev": 20, "worker": 25, "bothy-dev-registry": 2, "registry": 3, "buildkit": 10,
                 "blobs": 75, "snapshots": 80}
        with patch.object(disk_usage, "json_output",
                          side_effect=[{"paths": {"appRoot": str(root)}}, clusters]), \
             patch.object(disk_usage, "allocated_bytes",
                          side_effect=lambda path: sizes[path.name] * disk_usage.GB) as measure, \
             redirect_stdout(StringIO()) as report:
            self.assertEqual(disk_usage.apple_disks("dev"), root)
        paths = [call.args[0] for call in measure.call_args_list]
        self.assertEqual(paths, [root / "containers" / name for name in ("dev", "worker", "bothy-dev-registry")]
                         + [disk_usage.REGISTRY_CACHE, root / "containers/buildkit"]
                         + [root / "content/blobs", root / "snapshots"])
        self.assertIn("Registry cache: 3.00 GB", report.getvalue())
        self.assertIn("Tracked allocation: 60.00 GB", report.getvalue())
        self.assertIn("WARNING", report.getvalue())

    def test_partial_budget_reports_unavailable_and_warns_if_known_bytes_cross_limit(self):
        for builder_size, warning in [(59, False), (60, True)]:
            with self.subTest(builder_size=builder_size), \
                 patch.object(disk_usage, "json_output",
                              side_effect=[{"paths": {"appRoot": "/active"}}, []]), \
                 patch.object(disk_usage, "allocated_bytes",
                              side_effect=[None, None, builder_size * disk_usage.GB, None, None]), \
                 redirect_stdout(StringIO()) as report:
                disk_usage.apple_disks("missing")
            self.assertIn("Selected nodes: unavailable", report.getvalue())
            self.assertIn("Build registry: unavailable", report.getvalue())
            self.assertIn("Tracked allocation: unavailable", report.getvalue())
            self.assertEqual("WARNING" in report.getvalue(), warning)

    def test_missing_registry_cache_leaves_budget_incomplete(self):
        cluster = {"id": "dev", "configuration": {"nodes": [{"name": "dev"}]}}
        with patch.object(disk_usage, "json_output", side_effect=[{"paths": {"appRoot": "/active"}}, [cluster]]), \
             patch.object(disk_usage, "allocated_bytes",
                          side_effect=lambda path: None if path == disk_usage.REGISTRY_CACHE else disk_usage.GB), \
             redirect_stdout(StringIO()) as report:
            disk_usage.apple_disks("dev")
        self.assertIn("Registry cache: unavailable", report.getvalue())
        self.assertIn("60 GB budget check: incomplete", report.getvalue())

    def test_partial_cluster_inventory_preserves_known_nodes_and_marks_incomplete_budget(self):
        cases = [
            ({"id": "dev"}, False),
            ({"id": "dev", "configuration": {}}, False),
            ({"id": "dev", "configuration": {"nodes": [{"name": "dev"}, {}]}}, True),
        ]
        for cluster, has_known_node in cases:
            with self.subTest(cluster=cluster), \
                 patch.object(disk_usage, "json_output",
                              side_effect=[{"paths": {"appRoot": "/active"}}, [{}, cluster]]), \
                 patch.object(disk_usage, "allocated_bytes", return_value=disk_usage.GB), \
                 redirect_stdout(StringIO()) as report:
                disk_usage.apple_disks("dev")
            self.assertEqual("Node dev: 1.00 GB" in report.getvalue(), has_known_node)
            self.assertIn("Build registry: 1.00 GB", report.getvalue())
            self.assertIn("Tracked allocation: unavailable", report.getvalue())
            self.assertIn("60 GB budget check: incomplete", report.getvalue())

    def test_matches_only_postgres_data_device(self):
        self.assertEqual(disk_usage.data_device_writes(READING), ("254:0", 23456789))
        for reading in [None, READING.replace("/var/lib/postgresql/data", "/elsewhere"),
                        READING.replace("254:0 rbytes", "254:1 rbytes"),
                        READING.replace("wbytes=23456789", "wios=123")]:
            self.assertIsNone(disk_usage.data_device_writes(reading))
        self.assertEqual(disk_usage.data_device_writes(READING.replace("23456789", "0")), ("254:0", 0))

    def test_offline_engine_has_no_zero_valued_measurements(self):
        with patch.object(disk_usage, "json_output", return_value=None), \
             patch.object(disk_usage, "allocated_bytes") as measure, redirect_stdout(StringIO()) as report:
            self.assertIsNone(disk_usage.apple_disks("dev"))
        measure.assert_not_called()
        self.assertIn("Tracked allocation: unavailable", report.getvalue())
        self.assertNotIn("0.00 GB", report.getvalue())

    def test_brackets_writes_with_a_stable_container_identity(self):
        for after, stable in [(pod(), True), (pod(container_id="containerd://new"), False), (None, False)]:
            with self.subTest(after=after), \
                 patch.object(disk_usage, "output", side_effect=["dev", READING]) as run, \
                 patch.object(disk_usage, "json_output", side_effect=[{"items": [pod()]}, after]), \
                 redirect_stdout(StringIO()) as report:
                disk_usage.postgres_writes("dev", "dev", "apple", "ns")
            command = run.call_args.args
            self.assertEqual(command[:9], ("kubectl", "--context", "dev", "--request-timeout=5s",
                                            "-n", "ns", "exec", "postgres-123", "-c"))
            self.assertEqual(command[9], "postgres")
            self.assertEqual("23456789 bytes" in report.getvalue(), stable)
            self.assertEqual("containerd://old" in report.getvalue(), stable)
            self.assertEqual("unavailable" in report.getvalue(), not stable)
            if stable:
                self.assertRegex(report.getvalue(), r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\+00:00")

    def test_refuses_to_read_pods_if_selected_context_has_changed_owner(self):
        with patch.object(disk_usage, "output", return_value="other"), \
             patch.object(disk_usage, "json_output") as get, redirect_stdout(StringIO()) as report:
            disk_usage.postgres_writes("dev", "dev", "apple", "ns")
        get.assert_not_called()
        self.assertIn("unavailable", report.getvalue())

    def test_kind_does_not_start_or_inspect_apple_container(self):
        env = {"SELECTED_CLUSTER_NAME": "dev", "EXPECTED_K8S_CONTEXT": "kind-dev",
               "BOTHY_CLUSTER": "kind", "K8S_NAMESPACE": "test"}
        with patch.dict(os.environ, env), patch.object(disk_usage, "apple_disks") as apple, \
             patch.object(disk_usage, "postgres_writes") as postgres, redirect_stdout(StringIO()) as report:
            disk_usage.main()
        apple.assert_not_called()
        postgres.assert_called_once_with("dev", "kind-dev", "kind", "test")
        self.assertIn("Host free", report.getvalue())
