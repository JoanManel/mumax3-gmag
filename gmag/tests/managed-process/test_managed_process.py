"""Process-level managed-worker wire test (Linux CI, synthetic executables).

The tested server binary is real. Never run this against a deployed server.
No NVIDIA executable, simulator, origin service, or physical GPU is used.
"""
import argparse
import hashlib
import http.client
import json
import os
import pathlib
import secrets
import socket
import subprocess
import tempfile
import time
import uuid

GPU = 'GPU-00000000-0000-0000-0000-000000000001'
HOST = 'ci-host'
RECIPIENT = 'ci-mumax'
PROFILE = 'ci-profile'
SCOPE = 'ci-scope'
PROTOCOL = 'gmag-gpu-control/1'
PREFIX = '/coordination/v1/'
FIELDS = 'protocol action operation_id reservation_id authority_id authority_lineage recipient_id recipient_lineage expected_control_revision profile_id profile_revision mapping_digest gpu_keys scope'.split()


def require(ok, message):
    if not ok:
        raise AssertionError(message)


def compact(value):
    return json.dumps(value, ensure_ascii=True, separators=(',', ':'), allow_nan=False).encode('ascii')


def digest(value):
    return hashlib.sha256(compact(value)).hexdigest()


def port_pair():
    with socket.socket() as a, socket.socket() as b:
        a.bind(('127.0.0.1', 0)); b.bind(('127.0.0.1', 0))
        return a.getsockname()[1], b.getsockname()[1]


def call(port, token, method, path, body=None):
    c = http.client.HTTPConnection('127.0.0.1', port, timeout=3)
    try:
        c.request(method, path, body=None if body is None else compact(body), headers={'Authorization': 'Bearer '+token, 'Content-Type': 'application/json'})
        r = c.getresponse()
        return r.status, r.read(65537)
    finally:
        c.close()


def expect(reply, code):
    actual, raw = reply
    require(actual == code, f'HTTP {actual} instead of {code}')
    require(len(raw) <= 65536, 'oversized response')
    return raw


class Fixture:
    def __init__(self, root, server):
        self.root, self.server = root, server
        self.proc = None
        self.origin = socket.socket(); self.origin.bind(('127.0.0.1', 0)); self.origin.listen()
        self.origin.settimeout(0.1)
        self.admin, self.coord = port_pair()
        self.admin_token, self.token, self.origin_token = (secrets.token_hex(32) for _ in range(3))
        require(len({self.admin_token, self.token, self.origin_token}) == 3, 'test token collision')
        self.keys = [[HOST, GPU]]
        self.mapping = ['gmag-gpu-mapping/1', RECIPIENT, PROFILE, '1', self.keys, [[SCOPE, self.keys]]]
        for name in ('db', 'witness', 'credentials', 'work', 'spool'):
            (root/name).mkdir(mode=0o700)
        self.db = root/'db'/'worker.sqlite3'
        self.marker = root/'witness'/'continuity.json'
        token_path = root/'credentials'/'token'
        token_path.write_text(self.token+'\n', encoding='ascii'); token_path.chmod(0o600)
        self.sim = root/'fake-simulator'
        self.probe = root/'fake-inventory'
        self.probe.write_text(f'''#!/bin/sh
[ "$#" = 2 ] && [ "$1" = '--query-gpu=uuid' ] && [ "$2" = '--format=csv,noheader,nounits' ] || exit 91
printf '%s\\n' '{GPU}'
''', encoding='ascii')
        self.sim.write_text('''#!/bin/sh
[ "$#" = 2 ] && [ "$1" = '-test' ] && [ "$2" = '-gpu=0' ] || exit 92
printf 'initialization-only\\n' >> "$SYNTHETIC_PROBE_LOG"
''', encoding='ascii')
        self.probe.chmod(0o700); self.sim.chmod(0o700)
        self.probe_log = root/'simulator.log'
        self.config = {
            'Database': str(self.db), 'NvidiaSMI': str(self.probe), 'Executable': str(self.sim),
            'WorkDir': str(root/'work'), 'SpoolDir': str(root/'spool'), 'CgroupRoot': '/sys/fs/cgroup',
            'Listen': f'127.0.0.1:{self.admin}', 'AdminToken': self.admin_token, 'UUIDs': [GPU],
            'Environment': ['PATH=/usr/bin:/bin', 'SYNTHETIC_PROBE_LOG='+str(self.probe_log)],
            'Origins': [{'Address': f'127.0.0.1:{self.origin.getsockname()[1]}', 'OriginID': uuid.uuid4().hex, 'Worker': 'ci-worker', 'Credential': self.origin_token}],
            'ProbeTimeout': '5s', 'RequestTimeout': '3s', 'HeartbeatInterval': '1s', 'PollInterval': '1s',
            'Coordination': {'Marker': str(self.marker), 'Listen': f'127.0.0.1:{self.coord}', 'CredentialFile': str(token_path),
                             'AuthorityID': 'ci-central', 'AuthorityLineage': str(uuid.uuid4()), 'RecipientID': RECIPIENT, 'HostID': HOST,
                             'Profiles': [self.mapping], 'Access': [{'ProfileID': PROFILE, 'Grant': False, 'Deny': True}],
                             'MaxBodyBytes': 8192, 'MaxIdentifierBytes': 128}}
        self.config_path = root/'worker.json'
        self.config_path.write_bytes(compact(self.config)); self.config_path.chmod(0o600)

    def args(self, initialize=False):
        return [str(self.server), '-worker-config', str(self.config_path)] + (['-worker-init'] if initialize else [])

    def initialize(self):
        result = subprocess.run(self.args(True), cwd=self.root, capture_output=True, timeout=30)
        require(result.returncode == 0, 'synthetic managed initialization failed: '+result.stderr.decode(errors='replace')[-1000:])
        require(self.probe_log.read_text() == 'initialization-only\n', 'unexpected simulator invocation')
        require(self.db.is_file() and self.marker.is_file(), 'protected initialization missing state')

    def start(self):
        require(self.proc is None, 'duplicate test start')
        self.proc = subprocess.Popen(self.args(), cwd=self.root, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        deadline = time.monotonic()+15
        while time.monotonic() < deadline:
            if self.proc.poll() is not None:
                _, err = self.proc.communicate()
                raise AssertionError('managed server exited: '+err.decode(errors='replace')[-1000:])
            try:
                code, raw = call(self.coord, self.token, 'GET', PREFIX+'status')
                if code == 200:
                    return json.loads(raw)
            except OSError:
                pass
            time.sleep(.05)
        raise AssertionError('managed server did not become ready')

    def stop(self):
        p = self.proc
        require(p is not None and p.poll() is None, 'managed test server not running')
        p.terminate()  # SIGTERM to this isolated synthetic process only.
        _, err = p.communicate(timeout=15)
        self.proc = None
        require(p.returncode == 0, 'managed shutdown failed: '+err.decode(errors='replace')[-1000:])
        require(self.probe_log.read_text() == 'initialization-only\n', 'unexpected simulator execution')
        try:
            c, _ = self.origin.accept()
        except TimeoutError:
            pass
        else:
            c.close()
            raise AssertionError('managed deny allowed an origin connection')

    def close(self):
        if self.proc is not None:
            if self.proc.poll() is None:
                self.proc.kill()  # only synthetic CI process, never production
            self.proc.communicate(timeout=5)
        self.origin.close()

    def status(self):
        return json.loads(expect(call(self.coord, self.token, 'GET', PREFIX+'status'), 200))

    def assert_drained(self, status, manual):
        p, = status['profiles']
        q, = p['permissions']
        require(p['profile_id'] == PROFILE and p['mapping_digest'] == digest(self.mapping), 'mapping mismatch')
        require(p['gpu_keys'] == self.keys and p['scope'] == [SCOPE], 'scope mismatch')
        require(status['authority_state'] == 'healthy' and p['logical_drained'] is True and p['blockers'] == [], 'not logically drained')
        require(q['manual_enabled'] is manual and q['external_allowed'] is False and q['effective_allowed'] is False, 'permission mismatch')

    def exercise(self):
        self.initialize()
        initial = self.start(); self.assert_drained(initial, False)
        expect(call(self.admin, self.token, 'GET', '/control/v1/status'), 401)
        expect(call(self.coord, self.admin_token, 'GET', PREFIX+'status'), 401)
        admin = json.loads(expect(call(self.admin, self.admin_token, 'GET', '/control/v1/status'), 200))
        expect(call(self.admin, self.admin_token, 'POST', '/control/v1/permission', {'Session': admin['Session'], 'Revision': admin['Revision'], 'UUID': GPU, 'Enabled': True}), 200)
        s = self.status(); self.assert_drained(s, True)
        require(int(s['control_revision']) == int(initial['control_revision'])+1, 'manual revision mismatch')
        op = dict(protocol=PROTOCOL, action='deny', operation_id=str(uuid.uuid4()), reservation_id=str(uuid.uuid4()),
                  authority_id=s['authority_id'], authority_lineage=s['authority_lineage'], recipient_id=s['recipient_id'], recipient_lineage=s['recipient_lineage'],
                  expected_control_revision=s['control_revision'], profile_id=PROFILE, profile_revision='1', mapping_digest=digest(self.mapping), gpu_keys=self.keys, scope=[SCOPE])
        expect(call(self.coord, self.token, 'POST', PREFIX+'permission', op|{'action':'grant'}), 403)
        receipt = expect(call(self.coord, self.token, 'POST', PREFIX+'permission', op), 200)
        r = json.loads(receipt)
        require(all(r[k] == op[k] for k in FIELDS), 'receipt operation mismatch')
        require(r['semantic_sha256'] == digest([op[k] for k in FIELDS]) and r['result'] == 'committed' and r['code'] == 'applied', 'receipt content mismatch')
        require(int(r['new_control_revision']) == int(op['expected_control_revision'])+1, 'receipt revision mismatch')
        require(expect(call(self.coord, self.token, 'POST', PREFIX+'permission', op), 200) == receipt, 'replay changed receipt')
        lookup = PREFIX+'operations/'+op['operation_id']
        require(expect(call(self.coord, self.token, 'GET', lookup), 200) == receipt, 'lookup changed receipt')
        self.stop()
        restarted = self.start(); self.assert_drained(restarted, True)
        require(restarted['recipient_lineage'] == s['recipient_lineage'] and restarted['control_revision'] == r['new_control_revision'], 'restart changed durable identity/revision')
        require(expect(call(self.coord, self.token, 'GET', lookup), 200) == receipt, 'restart lost receipt')
        self.stop()
        marker = self.marker.read_bytes()
        with self.sim.open('ab') as f: f.write(b'\n# changed executable\n')
        result = subprocess.run(self.args(), cwd=self.root, capture_output=True, timeout=15)
        require(result.returncode != 0, 'changed effective configuration admitted')
        require(self.marker.read_bytes() == marker, 'failed reopen altered witness')
        require(self.probe_log.read_text() == 'initialization-only\n', 'changed configuration executed simulator')


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--server', required=True, type=pathlib.Path)
    a = p.parse_args()
    require(os.name == 'posix' and pathlib.Path('/sys/fs/cgroup/cgroup.controllers').is_file(), 'requires Linux cgroup v2 (no cgroup creation)')
    server = a.server.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix='gmag-managed-process-') as name:
        f = Fixture(pathlib.Path(name).resolve(), server)
        try: f.exercise()
        finally: f.close()
    print('PASS: managed process initialization, auth separation, deny/replay/lookup, clean restart and configuration mismatch; synthetic GPU only')


if __name__ == '__main__':
    main()
