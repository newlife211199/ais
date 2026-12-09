#!/usr/bin/env python3
"""Opt-in native negative controls, NOT an account manager or certification.

Uses only --version and models. Never starts login, logout, or a model prompt.
Native metadata commands may contact Google and refresh native credentials.
Raw native output (which may contain identity or secrets) is never emitted.
"""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

AUTH_OVERRIDES = (
    'GEMINI_API_KEY', 'GOOGLE_API_KEY', 'GOOGLE_APPLICATION_CREDENTIALS',
    'GOOGLE_GENAI_USE_VERTEXAI', 'GOOGLE_GENAI_USE_ENTERPRISE',
    'AGY_ADC_AUTH', 'AGY_CDE_ENTERPRISE_AUTH', 'AGY_CDE_SEAMLESS_AUTH',
    'AGY_ACCOUNT', 'AGY_LLM_GATEWAY_API_KEY', 'AGY_LLM_GATEWAY_CLIENT_KEY',
)
ROOT_OVERRIDES = (
    'GEMINI_HOME', 'ANTIGRAVITY_GEMINI_DIR', 'ANTIGRAVITY_APP_DATA_DIR',
    'ANTIGRAVITY_CREDENTIAL_SCOPE', 'ANTIGRAVITY_CONFIG_REL_DIR',
    'AGY_CLI_FORCE_FILE_TOKEN_STORAGE', 'AGY_ACP_FORCE_FILE_STORAGE',
)


def run_case(native, name, root, overrides, args, base_env, timeout=15):
    root.mkdir(mode=0o700, exist_ok=True)
    env = dict(base_env)
    for key in ROOT_OVERRIDES:
        env.pop(key, None)
    env.update(AGY_CLI_FORCE_FILE_TOKEN_STORAGE='1', AGY_CLI_DISABLE_AUTO_UPDATE='true')
    env.update(overrides)
    result = {'case': name}
    try:
        proc = subprocess.run([native, *args], env=env, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=timeout)
        output = (proc.stdout + proc.stderr).lower()
        result['exit'] = proc.returncode
        if proc.returncode == 1 and b'please sign in' in output:
            result['outcome'] = 'signed_out_unverified'
        elif b'flag' in output and (b'not defined' in output or b'unknown flag' in output):
            result['outcome'] = 'flag_rejected'
        elif proc.returncode == 0:
            result['outcome'] = 'shared_or_unverified'
        else:
            result['outcome'] = 'inconclusive'
    except subprocess.TimeoutExpired:
        result['outcome'] = 'timeout'
    except OSError:
        result['outcome'] = 'spawn_failed'
    result['private_root_file_count'] = sum(1 for path in root.rglob('*') if path.is_file())
    return result


def main(argv=None, base_env=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--native', help='Absolute path to the official agy binary, not an AIS shim')
    args = parser.parse_args(argv)
    env = dict(os.environ if base_env is None else base_env)
    conflicts = [key for key in AUTH_OVERRIDES if env.get(key)]
    if conflicts:
        print(json.dumps({'outcome':'ambient_auth_override', 'keys':conflicts}))
        return 2
    native = args.native or shutil.which('agy', path=env.get('PATH'))
    if not native or not Path(native).is_absolute() or Path(native).resolve().name in ('ais', 'ais.exe'):
        print(json.dumps({'outcome':'official_native_binary_required'}))
        return 2
    try:
        proc = subprocess.run([native, '--version'], env=env, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=5)
    except (OSError, subprocess.TimeoutExpired):
        print(json.dumps({'outcome':'version_unavailable'}))
        return 2
    version = proc.stdout.strip()
    if proc.returncode != 0 or not re.fullmatch(rb'\d{1,3}\.\d{1,3}\.\d{1,3}', version):
        print(json.dumps({'outcome':'unrecognized_native_version'}))
        return 2
    rows = []
    with tempfile.TemporaryDirectory(prefix='ais-agy-negative-') as tmp:
        base = Path(tmp)
        for name in ('native-dirs-file', 'native-dirs-scope', 'gemini-home', 'file-true', 'config-relative-dir', 'explicit-flags'):
            root = base / name
            overrides = {'ANTIGRAVITY_GEMINI_DIR':str(root), 'ANTIGRAVITY_APP_DATA_DIR':'antigravity-cli'}
            command = ['models']
            if name == 'native-dirs-scope':
                overrides['ANTIGRAVITY_CREDENTIAL_SCOPE'] = 'ais-negative-control'
            elif name == 'gemini-home':
                overrides = {'GEMINI_HOME':str(root)}
            elif name == 'file-true':
                overrides['AGY_CLI_FORCE_FILE_TOKEN_STORAGE'] = 'true'
            elif name == 'config-relative-dir':
                overrides = {'ANTIGRAVITY_CONFIG_REL_DIR':str(root)}
            elif name == 'explicit-flags':
                overrides = {}
                command = ['--gemini-dir', str(root), '--app-data-dir', 'antigravity-cli', 'models']
            rows.append(run_case(native, name, root, overrides, command, env))
    gemini = Path(env['HOME']) / '.gemini'
    gemini.mkdir(mode=0o700, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='ais-corrected-probe-', dir=gemini) as tmp:
        root = Path(tmp)
        rows.append(run_case(native, 'main-app_data_dir', root,
                             {}, ['--app_data_dir=' + root.name, 'models'], env))
    print(json.dumps({'native_version':version.decode('ascii'), 'home_changed':False,
                      'isolation_certified':False, 'cases':rows}, indent=2))
    # Even signed-out metadata does not prove interactive isolation or refresh.
    return 1


if __name__ == '__main__':
    raise SystemExit(main())
