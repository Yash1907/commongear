"""Opt-in loopback demo benchmark. Creates, cancels, and pauses one synthetic asset."""
import argparse, concurrent.futures, json, math, platform, statistics, time, uuid
import urllib.request, urllib.error
from datetime import datetime, timedelta, timezone
from pathlib import Path

parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--run',action='store_true',help='explicitly create synthetic benchmark reservations')
parser.add_argument('--requests',type=int,default=100)
parser.add_argument('--workers',type=int,default=20)
parser.add_argument('--output',type=Path,default=Path('docs/benchmarks/local.json'))
args=parser.parse_args()
if not args.run:parser.error('Pass --run to create synthetic benchmark data.')
if not 1<=args.requests<=1000 or not 1<=args.workers<=50:parser.error('requests 1–1000; workers 1–50')
base='http://127.0.0.1:8080'
org='10000000-0000-0000-0000-000000000001'

def call(method,path,body=None,identity='borrower',key=None):
    data=None if body is None else json.dumps(body).encode()
    headers={'Content-Type':'application/json','X-Demo-User':identity}
    if key:headers['Idempotency-Key']=key
    request=urllib.request.Request(base+path,data=data,headers=headers,method=method)
    start=time.perf_counter()
    try:
        with urllib.request.urlopen(request,timeout=20)as response:status=response.status;value=json.load(response)
    except urllib.error.HTTPError as error:status=error.code;value=json.load(error)
    return status,value,(time.perf_counter()-start)*1000

if call('GET','/api/health')[1].get('demo') is not True:raise SystemExit('Only the local synthetic demo may be benchmarked.')
asset={'name':'Synthetic benchmark asset','category':'Benchmark','description':'Controlled load-test fixture.','tag':'BENCH-'+uuid.uuid4().hex[:12],'location':'Test fixture','icon':'package','enabled':True}
status,result,_=call('POST',f'/api/orgs/{org}/assets',asset,'manager')
if status!=200:raise SystemExit(result)
asset_id=result['id']
start=datetime.now(timezone.utc)+timedelta(days=10)
body={'asset_id':asset_id,'start':start.isoformat(),'end':(start+timedelta(hours=1)).isoformat()}
results=[]
try:
    for name,shared in [('competing_bookings',False),('idempotent_replays',True)]:
        shared_key=uuid.uuid4().hex
        begin=time.perf_counter()
        with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers)as pool:
            rows=list(pool.map(lambda _:call('POST',f'/api/orgs/{org}/reservations',body,key=shared_key if shared else uuid.uuid4().hex),range(args.requests)))
        elapsed=time.perf_counter()-begin
        ids={row[1]['id']for row in rows if row[0]in(200,201) and 'id'in row[1]}
        counts={str(code):sum(row[0]==code for row in rows)for code in sorted({row[0]for row in rows})}
        if len(ids)!=1 or counts.get('201')!=1:raise RuntimeError(f'Correctness failed: {counts}, ids={len(ids)}')
        if shared and counts.get('200',0)!=args.requests-1:raise RuntimeError('Replay correctness failed')
        if not shared and counts.get('409',0)!=args.requests-1:raise RuntimeError('Conflict correctness failed')
        durations=sorted(row[2]for row in rows)
        percentile=lambda p:round(durations[min(len(durations)-1,math.ceil(p*len(durations))-1)],2)
        results.append({'scenario':name,'requests':args.requests,'workers':args.workers,'statuses':counts,'unique_reservations':len(ids),'elapsed_seconds':round(elapsed,3),'requests_per_second':round(args.requests/elapsed,1),'p50_ms':percentile(.5),'p95_ms':percentile(.95),'p99_ms':percentile(.99)})
        for reservation in ids:call('POST',f'/api/orgs/{org}/reservations/{reservation}/cancel',{})
finally:
    asset['enabled']=False
    call('PUT',f'/api/orgs/{org}/assets/{asset_id}',asset,'manager')
report={'timestamp_utc':datetime.now(timezone.utc).isoformat(),'environment':{'os':platform.system(),'architecture':platform.machine(),'processor':platform.processor(),'python':platform.python_version(),'database':'Local PostgreSQL 18.7','transport':'loopback HTTP; Go API; Python threaded load generator'},'results':results,'limitations':'Small synthetic workload on one developer laptop, includes client overhead and contention. Not a production capacity or real-user claim.'}
args.output.parent.mkdir(parents=True,exist_ok=True);args.output.write_text(json.dumps(report,indent=2),encoding='utf-8');print(json.dumps(report,indent=2))
