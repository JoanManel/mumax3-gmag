"""Run the pinned GPUadmin Python client against a CI-built managed server.

The adapter is an external input, never copied into this public fork. Both
modules must match the immutable GPUadmin v1.0 reference blobs. Only synthetic
fixture state is touched. No production delegation or physical policy is tested.
"""
import argparse
import hashlib
import pathlib
import sys
import tempfile

from test_managed_process import Fixture

EXPECTED = {
    'mumax_coordination.py': '80b437943f88b45f08432221964973239870093d',
    'control_wire.py': 'a0e42b061d7dd1949eb4a04ac5893da4e0ef2e09',
}


def blob_id(path):
    data = path.read_bytes()
    return hashlib.sha1(f'blob {len(data)}\0'.encode('ascii') + data).hexdigest()


def exercise(server, adapter):
    for name, expected in EXPECTED.items():
        if blob_id(adapter / name) != expected:
            raise ValueError(f'Unexpected adapter blob: {name}')
    sys.path.insert(0, str(adapter))
    from mumax_coordination import Client, Enrollment, CommandUncertain
    with tempfile.TemporaryDirectory(prefix='gmag-wire-acceptance-') as name:
        f = Fixture(pathlib.Path(name), server, grant=True)
        try:
            f.initialize()
            s = f.start()
            # Synthetic fixture bootstrap only. Production enrollment must
            # establish recipient lineage independently, not trust on first use.
            enrollment = Enrollment.create(
                authority_id=f.config['Coordination']['AuthorityID'],
                authority_lineage=f.config['Coordination']['AuthorityLineage'],
                recipient_id=f.config['Coordination']['RecipientID'],
                recipient_lineage=s['recipient_lineage'], mappings=[f.mapping])
            c = Client(host='127.0.0.1', port=f.coord, token=f.token,
                       enrollment=enrollment, timeout=3, max_response_bytes=65536)
            s = c.status()
            assert s['profiles'][0]['logical_drained'] is True
            grant = f.make_op(s, 'grant')
            receipt = c._post_permission(grant)
            assert c.receipt(grant['operation_id'], expected=grant) == receipt
            assert c.status()['profiles'][0]['permissions'][0]['effective_allowed'] is True
            deny = f.make_op(c.status(), 'deny')
            exchange = c._exchange

            def lost(method, path, body=None):
                response = exchange(method, path, body)
                assert method == 'POST' and response[0] == 200
                # Discard the real committed HTTP response before delivery
                # to the client parser. This models loss, not a TCP fault test.
                raise OSError('synthetic response loss after actual commit')

            c._exchange = lost
            try:
                c._post_permission(deny)
            except CommandUncertain:
                pass
            else:
                raise AssertionError('expected uncertain result')
            finally:
                c._exchange = exchange
            deny_receipt = c.receipt(deny['operation_id'], expected=deny)
            assert deny_receipt is not None
            s = c.status()
            assert s['control_revision'] == '2'
            assert s['profiles'][0]['logical_drained'] is True
            assert c._post_permission(grant) == receipt
            assert c.status()['profiles'][0]['logical_drained'] is True
            again = f.make_op(c.status(), 'grant')
            assert c._post_permission(again)
            f.stop()
            f.start()
            assert c.status()['control_revision'] == '3'
            assert c.status()['profiles'][0]['permissions'][0]['effective_allowed'] is True
            assert c.receipt(deny['operation_id'], expected=deny) == deny_receipt
            f.stop()
        finally:
            f.close()
    print('PASS pinned Python client: grant, deny, lost committed response, GET reconciliation, replay, regrant and restart')


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--server', required=True, type=pathlib.Path)
    p.add_argument('--adapter-dir', required=True, type=pathlib.Path)
    a = p.parse_args()
    exercise(a.server.resolve(strict=True), a.adapter_dir.resolve(strict=True))
