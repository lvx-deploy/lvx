import copy, sys
ns = {'__name__': 'worker_under_test'}
exec(compile(sys.stdin.read(), 'image_build_worker.py', 'exec'), ns)
writes = []
ns['write_task'] = lambda task: writes.append(copy.deepcopy(task)) or True
ns['cw_log'] = lambda *args, **kwargs: None
task = {'destination': {'ami': {'fingerprint': 'sha256:test'}}}
ns['record_created_ami'](task, task['destination']['ami'], 'ami-123')
assert writes[0]['destination']['ami']['pending_ami_id'] == 'ami-123'
tags = ns['image_create_tags']('prj-test', 'img-test', 'bundle', 'sha256:test')
assert {item['ResourceType'] for item in tags} == {'image', 'snapshot'}
for item in tags:
    values = {entry['Key']: entry['Value'] for entry in item['Tags']}
    assert values['lvx-deploy:project_id'] == 'prj-test'
    assert values['lvx-deploy:image_id'] == 'img-test'
    assert values['lvx-deploy:managed'] == 'true'
    assert values['lvx-deploy:fingerprint'] == 'sha256:test'
ns['fail_task'](task, RuntimeError('image did not become available'))
assert task['destination']['ami']['pending_ami_id'] == 'ami-123'
assert 'No launch image was created' not in task['error']['message']
other = {'destination': {'ami': {}}}
ns['fail_task'](other, RuntimeError('container failed'))
assert 'No launch image was created' in other['error']['message']
ns['write_task'] = lambda task: False
try:
    ns['record_created_ami']({'destination': {}}, {}, 'ami-456')
    raise AssertionError('unconfirmed task write was accepted')
except RuntimeError as err:
    assert 'ami-456' in str(err)
