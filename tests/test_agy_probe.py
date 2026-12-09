"""Tests for the opt-in native probe; never invokes the installed agy."""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import unittest

SPEC = importlib.util.spec_from_file_location('agy_probe', Path(__file__).with_name('native_agy_probe.py'))
probe = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(probe)

class ProbeTests(unittest.TestCase):
    def fixture(self, root, body):
        path = root / 'native-agy'
        path.write_text('#!/bin/sh\n' + body)
        path.chmod(0o700)
        return str(path)

    def test_signed_out_is_not_certification_and_secrets_are_not_reported(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            native = self.fixture(base, 'printf "Please sign in to view available models. DO-NOT-LOG-SECRET" >&2\nexit 1\n')
            result = probe.run_case(native, 'fixture', base / 'profile', {}, ['models'], dict(os.environ), timeout=2)
            self.assertEqual(result['outcome'], 'signed_out_unverified')
            self.assertNotIn('DO-NOT-LOG', json.dumps(result))

    def test_success_in_empty_root_does_not_certify_isolation(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            native = self.fixture(base, 'printf "cached models DO-NOT-LOG-SECRET"\n')
            result = probe.run_case(native, 'fixture', base / 'profile', {}, ['models'], dict(os.environ), timeout=2)
            self.assertEqual(result['outcome'], 'shared_or_unverified')
            self.assertEqual(result['private_root_file_count'], 0)
            self.assertNotIn('DO-NOT-LOG', json.dumps(result))

    def test_native_flag_rejection_is_reported_without_raw_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            native = self.fixture(base, 'echo "flag --gemini-dir not defined: DO-NOT-LOG" >&2\nexit 2\n')
            result = probe.run_case(native, 'fixture', base / 'profile', {}, ['models'], dict(os.environ), timeout=2)
            self.assertEqual(result['outcome'], 'flag_rejected')
            self.assertNotIn('DO-NOT-LOG', json.dumps(result))

    def test_timeout_is_inconclusive(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            native = self.fixture(base, 'exec sleep 10\n')
            result = probe.run_case(native, 'fixture', base / 'profile', {}, ['models'], dict(os.environ), timeout=0.1)
            self.assertEqual(result['outcome'], 'timeout')

    def test_credential_override_stops_before_native_execution(self):
        with tempfile.TemporaryDirectory() as tmp:
            native = self.fixture(Path(tmp), 'exit 0\n')
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                code = probe.main(['--native', native], {'HOME':tmp,'GOOGLE_API_KEY':'DO-NOT-LOG'})
            self.assertNotEqual(code, 0)
            data = json.loads(output.getvalue())
            self.assertEqual(data['outcome'], 'ambient_auth_override')
            self.assertNotIn('DO-NOT-LOG', output.getvalue())

if __name__ == '__main__':
    unittest.main(verbosity=2)
