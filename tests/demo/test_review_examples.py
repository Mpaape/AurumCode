"""Check the demo data seen by review without calling a real service."""
import json
import os
from pathlib import Path
import runpy
import subprocess
import tempfile
import unittest
from unittest import mock


DEMO = Path(__file__).resolve().parents[2] / "demo"


class ReviewExamples(unittest.TestCase):
    def test_request_uses_one_slash(self):
        for script in ["boilerplate/assistente.py", "etapas/correcao.py"]:
            for suffix in ["", "/", "//"]:
                url = "https://api.example.com/v1"
                env = {"ASSISTENTE_BASE_URL": url + suffix, "ASSISTENTE_API_KEY": "demo"}
                with self.subTest(script=script, suffix=suffix), mock.patch.dict(os.environ, env):
                    app = runpy.run_path(str(DEMO / "do-zero" / script))
                    with mock.patch("urllib.request.urlopen") as send:
                        send.return_value.__enter__.return_value.read.return_value = json.dumps(
                            {"choices": [{"message": {"content": "ok"}}]})
                        self.assertEqual(app["perguntar"]("oi"), "ok")
                        req = send.call_args.args[0]
                        self.assertEqual(req.full_url, url + "/chat/completions")
                        self.assertEqual(req.get_header("Authorization"), "Bearer demo")

    def test_redaction_canary_only_in_generated_findings(self):
        plugin = DEMO / "tutoriais/plugin-agendado/plugin-exemplo"
        for case in ("misto", "nao-verificado", "degradado", "tres-achados"):
            with self.subTest(case=case), tempfile.TemporaryDirectory() as tmp:
                original = (plugin / "fixtures" / case / "findings.json").read_text()
                self.assertNotIn("token=", original)
                subprocess.run([plugin / "plugin.sh", case, tmp], check=True)
                result = (Path(tmp) / "security-scan/findings.json").read_text()
                self.assertIn("token=valor-sintetico", result)
                self.assertNotIn("@@CANARIO@@", result)
                self.assertEqual(json.loads(result), json.loads(original.replace(
                    "@@CANARIO@@", "token=" + "valor-sintetico-123456")))

    def test_tls_example_only_in_disposable_diff(self):
        tutorial = DEMO / "tutoriais/camadas"
        self.assertNotIn("verify=False", (tutorial / "servico-mudanca/app.py").read_text())
        with tempfile.TemporaryDirectory() as tmp:
            subprocess.run(["bash", "-c", 'source "$1"; STATE="$2"; repo_camadas teste servico',
                            "test", tutorial / "run.sh", tmp], check=True)
            path = Path(tmp) / "teste"
            diff = subprocess.check_output(["git", "-C", path, "diff", "main...HEAD", "--", "app.py"], text=True)
            self.assertIn("verify=False", diff)
            self.assertIn("verify=False", (path / "app.py").read_text().splitlines()[11])


if __name__ == "__main__":
    unittest.main()
