import tempfile
import os
import json
import simulated as s

with tempfile.TemporaryDirectory() as d:
    path = os.path.join(d, 'net.deb')
    query = s.firmware_query('unifi',s.PLATFORM).replace('limit=1&','limit=10&')
    s.download(f'{s.FW_API}?{query}',path,1<<20,15)
    for row in json.loads(s._read(path))['_embedded']['firmware']:
        version,sha=s.latest({'_embedded':{'firmware':[row]}},'unifi',s.PLATFORM)
        if version == s.PINS['debs'][1]['version']:
            continue
        print('Prior candidate:',version,sha,flush=True)
        s.fetch_deb('unifi',version,sha,path)
        matter=s.required_matter(s.deb_control(path),version)
        mv,ms=s.latest(s.metadata(path,'unifi-matter-controller',s.PLATFORM,matter),'unifi-matter-controller',s.PLATFORM)
        assert mv==matter
        print('Required Matter:',mv,ms)
        break
    else:
        raise RuntimeError('No prior release')
