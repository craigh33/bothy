from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
from dashboard import rows


class DashboardTest(unittest.TestCase):
    def test_sources_ports_and_readiness(self):
        state = {"projects": ["api", "web"], "builds": ["api"], "sources": {"api": "published"},
                 "ports": {"api:80": {"local": 8080}, "api:9000": {"local": 9001}}}
        workloads = [{"metadata": {"name": name}, "spec": {"replicas": 2},
                      "status": {"readyReplicas": 1}} for name in ("web", "mail", "api")]
        self.assertEqual(rows(state, workloads), [
            ("api", "local", "1/2", "8080, 9001", "published"),
            ("mail", "add-on", "1/2", "-", ""),
            ("web", "published", "1/2", "-", ""),
        ])
