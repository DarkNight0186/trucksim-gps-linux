"""Plays the app's part against a running server."""
import json,sys,re,hmac,hashlib,os,base64,urllib.parse,urllib.request,urllib.error,time
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
B='http://127.0.0.1:31377';DEV='ab'*16
def call(path,h={},data=None,method=None,dev=DEV):
    h=dict(h); 
    if dev: h['X-TSGPS-Device']=dev
    r=urllib.request.Request(B+path,data=json.dumps(data).encode() if data is not None else None,headers=h,method=method)
    try: x=urllib.request.urlopen(r)
    except urllib.error.HTTPError as e: x=e
    b=x.read()
    try: return x.status,json.loads(b),x.headers
    except ValueError: return x.status,b,x.headers
E64=lambda b:base64.urlsafe_b64encode(b).decode().rstrip('=');D64=lambda s:base64.urlsafe_b64decode(s+'='*(-len(s)%4))
def check(name,ok,info=''):
    print('ok  ' if ok else 'FAIL',name,'' if ok else info); check.bad+=not ok
check.bad=0
a=call('/api/ets2/telemetry');check('unknown device gets no data',a[:2]==(403,{'error':'approval_required'}),a)
check('approval',call('/local/approve?id='+DEV,{'X-Local':'1'},method='POST',dev=None)[0]==200)
t=call('/api/ets2/telemetry')[1]; g=t['game']
check('connected',g['connected'] and g['gameName']=='ETS2',g)
check('version from log',g['gameProductVersion']=='1.54.2.6',g)
check('dates',g['time']=='0001-01-02T01:00:00Z' and g['nextRestStopTime']=='0001-01-02T07:40:00Z',g)
k=t['truck'];check('truck',(k['make'],k['speed'],k['fuel'],k['gear'],k['licensePlate'],k['fuelCapacity'],k['engineRpmMax'])==('Scania',81.0,640.5,-1,'B TS 42',1000.0,2400.0),k)
check('position',k['placement']=={'x':10123.25,'y':45.5,'z':-9876.75,'heading':.25,'pitch':0,'roll':0},k['placement'])
j=t['job'];check('job',(j['destinationCity'],j['cargo'],j['income'],j['jobMarket'],j['cargoLoaded'],j['plannedDistanceKm'],j['sourceCompanyId'])==('Köln','Käse',25000,'freight_market',True,570,'tradeaux'),j)
check('deadline',j['deadlineTime']=='0001-01-03T02:00:00Z' and j['remainingTime']=='0001-01-02T01:00:00Z',j)
check('navigation',t['navigation']=={'estimatedTime':'0001-01-01T02:00:00.5','estimatedDistance':123456,'speedLimit':90},t['navigation'])
check('trailers',len(t['trailers'])==10 and t['trailers'][0]['attached'] and t['trailers'][0]['placement']['x']==10123.25)
check('gameplay',t['gameplay']['onJob'] and t['gameplay']['tollgateDetails']['payAmount']==42,t['gameplay'])
def schema():
    src=open(sys.argv[1]).read();cls={}
    for m in re.finditer(r'public class (\w+)\s*\{(.*?)\n    \}',src,re.S): cls[m[1]]=re.findall(r'public ([\w<>?, ]+) (\w+) \{ get',m[2])
    cc=lambda n:n[0].lower()+n[1:]
    def walk(c,v,p):
        want={cc(n) for _,n in cls[c]};
        if set(v)!=want: yield p,set(v)^want
        for ty,n in cls[c]:
            x=v.get(cc(n));ty=ty.strip('?')
            if ty.startswith('List<'): ty=ty[5:-1];x=x and x[0]
            if ty in cls and isinstance(x,dict): yield from walk(ty,x,p+'.'+n)
    return list(walk('TelemetryV1',t,''))
d=schema();check('JSON fields equal the Windows server',not d,d)
raw=urllib.request.urlopen(urllib.request.Request(B+'/api/ets2/telemetry',headers={'X-TSGPS-Device':DEV})).read().decode();check('floats keep a decimal point','"pitch":0.0' in raw)
check('no device id is refused',call('/api/ets2/telemetry',dev=None)[0]==403)
check('unlinked device gets a pairing offer',call('/api/ets2/telemetry')[2]['X-TSGPS-Pair']=='offer')
s=json.load(urllib.request.urlopen(urllib.request.Request(B+'/local/pair',headers={'X-Local':'1'},method='POST')));check('local page QR',s['qr'].startswith('data:image/png') and s['game']['telemetry'],{k:v for k,v in s.items() if k!='qr'})
open('/tmp/qr.png','wb').write(base64.b64decode(s['qr'].split(',')[1]))
import cv2;uri=cv2.QRCodeDetector().detectAndDecode(cv2.imread('/tmp/qr.png'))[0]
q=dict(urllib.parse.parse_qsl(uri.split('?')[1]));print('    ',re.sub('s=[^&]+','s=…',uri));sec=D64(q['s']);n=os.urandom(16)
bad=call('/api/pair/complete',data={'deviceId':DEV,'proof':E64(b'x'*32),'nonce':E64(n)});check('wrong proof refused',bad[0]==404,bad)
pf=lambda key:{'deviceId':DEV,'deviceName':'Test phone','proof':E64(hmac.new(key,DEV.encode()+n,hashlib.sha256).digest()),'nonce':E64(n)}
r=call('/api/pair/complete',data=pf(sec));e=D64(r[1]['env']);me=json.loads(AESGCM(sec).decrypt(e[:12],e[12:],None));key=D64(me['deviceKey']);check('pairing by QR',r[0]==200 and len(key)==32 and me['pcId']==q['pc'],me)
check('code works once',call('/api/pair/complete',data=pf(sec))[0]==404)
check('linked: no more offer',call('/api/ets2/telemetry')[2]['X-TSGPS-Pair'] is None)
P='/api/game/';ks={'X-TSGPS-Profile-Keys':'user_profile.active_mods;user_profile.company_name'}
s=call(P+'state?game=ets2',ks)[1];check('state',s['gameRunning'] and s['revision']>=1 and s['steamName']=='Trucker "Jo"',s)
ps=call(P+'profiles?game=ets2')[1]['profiles'];check('profiles',ps[0]['name']=='Jo' and ps[0]['type']=='local',ps)
v=call(P+f"profile?game=ets2&id={ps[0]['id']}&type=local",ks)[1];check('profile values',v['values']=={'user_profile.active_mods':['"map|Map"','"x|X"'],'user_profile.company_name':'"Jo Trans"'},v)
f=call(P+'files?game=ets2',data={'mod':['map.scs','../x','no.scs'],'workshop':['1']})[1];check('mod files',list(f['mod'])==['map.scs'] and f['mod']['map.scs']['size']==7,f)
check('DNS rebinding refused',call(P+'profiles?game=ets2',{'Host':'evil.example'})[0]==403)
H={'X-TSGPS-Quick-Save':'1','X-TSGPS-Save':'economy.player>hq_city;economy.game_time','X-TSGPS-Profile':'local/'+ps[0]['id'],'X-TSGPS-Config':'g_lang,nope','X-TSGPS-Log':urllib.parse.quote(r'(?<=\[mod\]) mounted (?<m>\S+)'),'X-TSGPS-Events-Seen':'0:0','X-TSGPS-Files':urllib.parse.quote('tmp|{temp}/../etc/passwd|x',safe='|')}
call('/api/ets2/telemetry',H);time.sleep(1.3);H['X-TSGPS-Quick-Save']='2';call('/api/ets2/telemetry',H);time.sleep(1.2);t=call('/api/ets2/telemetry',H)[1]
check('save values',t['save']['read'] and t['save']['read']['values']=={'economy.player>hq_city':'berlin','economy.game_time':'77'},t['save'])
check('quick save pressed once',t['save']['quickSave']['pressCount']==1 and t['save']['quickSave']['inputActive'],t['save'])
check('config',t['config']=={'g_lang':'de_de','nope':None},t['config'])
check('log lines',len(t['log']['lines'])==1 and 'map.scs' in t['log']['lines'][0],t['log'])
check('events',any(e['kind']=='player.tollgate.paid' for e in t['events']['entries']),t['events'])
check('path escape refused',t['files'] is None,t['files'])
check('unlink',call('/api/pair/unlink',data=pf(key))[0]==200)
print('FAILED' if check.bad else 'ALL PASSED',check.bad);sys.exit(check.bad>0)
