#!/usr/bin/env python3
"""Local orchestration fixtures. These are NOT evidence of provider OAuth success."""
import concurrent.futures
import hashlib
import json
import os
import pty
import select
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import termios
import time
import unittest

ROOT = Path(__file__).resolve().parents[1]
BINARY = Path(os.environ.get('AIS_TEST_BINARY', str(ROOT / 'dist/ais'))).resolve()
FIXTURE = r'''#!/usr/bin/env python3
import json, os, pathlib, sys, time
name=pathlib.Path(sys.argv[0]).name
root=pathlib.Path(os.environ.get('AIS_AGY_PROFILE_ROOT' if name=='agy' else ('CODEX_HOME' if name=='codex' else 'CLAUDE_CONFIG_DIR'),os.environ['HOME']))
args=sys.argv[1:]
if args==['--version']:
 print('codex-cli 0.172.0' if name=='codex' else ('1.5.27' if name=='agy' else '2.1.334 (Claude Code)'));sys.exit(0)
if name=='agy' and os.environ.get('AIS_AGY_PROFILE_ROOT'):
 gemini=pathlib.Path(os.environ['HOME'])/'.gemini'
 link=root/'.ais-agy-link.json'
 expected=gemini/json.loads(link.read_text())['app_data_dir'] if link.exists() else root
 if args and args[0].startswith('--app_data_dir='):
  actual=pathlib.Path(os.path.abspath(gemini/args[0].split('=',1)[1]));args=args[1:]
 elif args and args[0]=='acp':
  gd=next((x.split('=',1)[1] for x in args if x.startswith('--gemini-dir=')),None)
  ad=next((x.split('=',1)[1] for x in args if x.startswith('--app-data-dir=')),None)
  if gd is None or ad is None:sys.exit(93)
  actual=pathlib.Path(os.path.abspath(pathlib.Path(gd)/ad))
 else:sys.exit(94)
 if actual!=expected:sys.exit(95)
 root=expected
if args==['login'] or args==['auth','login','--claudeai'] or (name=='agy' and args[:2]==['acp','--login']):
 if os.environ.get('FAIL_LOGIN'):sys.exit(9)
 if os.environ.get('WAIT_LOGIN'):
  pathlib.Path(os.environ['WAIT_LOGIN']).touch()
  time.sleep(30)
 root.mkdir(parents=True,exist_ok=True)
 cred=root/('antigravity-oauth-token' if name=='agy' else 'fixture-auth');cred.write_text('FIXTURE-NOT-A-REAL-TOKEN');cred.chmod(0o600);sys.exit(0)
if args==['logout'] or args==['auth','logout']:
 for fname in ('antigravity-oauth-token','auth.json','fixture-auth','.credentials.json'):
  p=root/fname
  if p.exists():p.unlink()
 sys.exit(0)
if args==['login','status'] or args==['auth','status'] or (name=='agy' and args==['models']):
 ok=(root/('antigravity-oauth-token' if name=='agy' else 'fixture-auth')).exists()
 print(('Logged in using ChatGPT' if ok else 'Not logged in') if name=='codex' else (('models available' if ok else 'Please sign in to view available models.') if name=='agy' else json.dumps({'loggedIn':ok,'authMethod':'claude.ai' if ok else 'none','apiProvider':'firstParty'})));sys.exit(0 if ok else 1)
if name=='agy' and args==['usage','--json']:
 if not (root/'antigravity-oauth-token').exists():sys.exit(1)
 fraction=0.25 if root.name=='antigravity-cli-2' else 0.75
 print(json.dumps({'status':'SUCCESS','command':{'name':'usage','data':{'groups':[{'name':'Gemini Models','buckets':[{'name':'Weekly Limit Remaining','window':'weekly','remaining_fraction':fraction,'reset_time':'2026-12-13T13:46:47Z'}]}]}}}));sys.exit(0)
if name=='codex' and args==['app-server','--stdio']:
 for line in sys.stdin:
  req=json.loads(line)
  if req.get('method')=='initialize':
   print(json.dumps({'id':req['id'],'result':{'codexHome':str(root)}}),flush=True)
  elif req.get('method')=='account/rateLimits/read':
   if not (root/'fixture-auth').exists():
    print(json.dumps({'id':req['id'],'error':{'code':-32600,'message':'codex account authentication required to read rate limits'}}),flush=True);sys.exit(0)
   used=10 if root.name=='.codex' else 35
   print(json.dumps({'id':req['id'],'result':{'rateLimits':{'limitId':'codex','primary':{'usedPercent':used,'windowDurationMins':300},'secondary':{'usedPercent':22,'windowDurationMins':10080,'resetsAt':1797429316}}}}),flush=True);sys.exit(0)
 sys.exit(0)
if name=='claude' and '--ax-screen-reader' in args:
 used='20'
 fa=root/'fixture-auth'
 if fa.exists():
  txt=fa.read_text()
  if txt.startswith('USED='):used=txt.split('=',1)[1].strip()
 sys.stdout.write('> ');sys.stdout.flush()
 while True:
  line=sys.stdin.readline()
  if not line:break
  if '/usage' in line:
   sys.stdout.write(f'Current session\r\n{used}% used\r\nResets in 2h\r\nCurrent week (all models)\r\n30% used\r\nResets in 3d\r\n')
   sys.stdout.flush()
  elif '/exit' in line:break
 sys.exit(0)
if args and args[0]=='--wait':
 print(str(root),flush=True)
 while not pathlib.Path(args[1]).exists():time.sleep(0.01)
 print(str(root),flush=True);sys.exit(0)
if args and args[0]=='--exit':sys.exit(int(args[1]))
if args and args[0]=='--signal':
 print('ready',flush=True)
 while True:time.sleep(1)
print(json.dumps({'args':args,'cwd':os.getcwd(),'home':os.environ['HOME'],'root':str(root),'stdin':'' if sys.stdin.isatty() else sys.stdin.read(),'pid':os.getpid()}))
'''

class AISAcceptance(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory(prefix='ais-e2e-');self.base=Path(self.tmp.name)
  self.home=self.base/'home';self.home.mkdir();self.native=self.base/'native';self.native.mkdir()
  self.shims=self.base/'shims';self.shims.mkdir()
  for name in ['codex','claude','agy']:
   p=self.native/name;p.write_text(FIXTURE);p.chmod(0o700)
   (self.shims/name).symlink_to(BINARY)
  self.env={'HOME':str(self.home),'AIS_HOME':str(self.home/'.ais'),'PATH':str(self.shims)+os.pathsep+str(self.native)+os.pathsep+os.environ['PATH']}
  if os.environ.get('GOCOVERDIR'):self.env['GOCOVERDIR']=os.environ['GOCOVERDIR']
  self.children=[]
 def tearDown(self):
  for p in self.children:
   if p.poll() is None:p.kill();p.wait()
   if p.stdout:p.stdout.close()
   if p.stderr:p.stderr.close()
  self.tmp.cleanup()
 def run_ais(self,*args,ok=True,env=None,input=''):
  p=subprocess.run([str(BINARY),*args],env=env or self.env,input=input,text=True,capture_output=True,timeout=20,cwd=self.base)
  if ok:self.assertEqual(p.returncode,0,p.stderr)
  else:self.assertNotEqual(p.returncode,0,p.stdout)
  return p
 def native_run(self,*args):
  return subprocess.run([str(self.shims/'codex'),*args],env=self.env,input='piped input',text=True,capture_output=True,timeout=10,cwd=self.base)
 def state(self):return json.loads((self.home/'.ais/state.json').read_text())
 def test_passthrough_argv_stdin_cwd_and_exit(self):
  p=self.native_run('with space','--flag','quotes\'"','$()','--','')
  self.assertEqual(p.returncode,0,p.stderr);j=json.loads(p.stdout)
  self.assertEqual(j['args'],['with space','--flag','quotes\'"','$()','--','']);self.assertEqual(j['stdin'],'piped input')
  self.assertEqual(Path(j['cwd']).resolve(),self.base.resolve());self.assertEqual(j['home'],str(self.home))
  self.assertFalse((self.home/'.ais').exists());self.assertEqual(self.native_run('--exit','37').returncode,37)
 def test_concurrent_sessions_switch_relogin_remove(self):
  self.run_ais('add','codex','work');root_a=json.loads(self.native_run().stdout)['root']
  done=self.base/'done';p=subprocess.Popen([str(self.shims/'codex'),'--wait',str(done)],env=self.env,stdout=subprocess.PIPE,text=True);self.children.append(p)
  self.assertEqual(p.stdout.readline().strip(),root_a)
  self.run_ais('add','codex','personal');self.run_ais('codex','personal')
  root_b=json.loads(self.native_run().stdout)['root'];self.assertNotEqual(root_a,root_b)
  self.run_ais('login','codex','work');self.run_ais('rm','codex','work')
  done.touch();self.assertEqual(p.stdout.readline().strip(),root_a);self.assertEqual(p.wait(timeout=5),0)
  self.assertTrue(Path(root_a,'fixture-auth').exists())
  self.assertEqual(json.loads(self.native_run().stdout)['root'],root_b)
 def test_claude_and_failed_login_rollback(self):
  self.run_ais('add','claude','max01');before=self.state()
  self.run_ais('login','claude','max01',env=dict(self.env,FAIL_LOGIN='1'),ok=False)
  self.assertEqual(before,self.state());self.run_ais('doctor','--auth')
 def test_parallel_add_and_restart(self):
  with concurrent.futures.ThreadPoolExecutor(max_workers=6) as ex:
   list(ex.map(lambda i:self.run_ais('add','codex',f'p{i}'),range(12)))
  self.assertEqual(len(self.state()['profiles']),12)
  self.assertIn('Accounts (12)',self.run_ais('ls').stdout)
 def test_arrow_menu_color_and_plain_numeric_fallback(self):
  self.run_ais('add','codex','work');self.run_ais('add','codex','personal')
  def tty_menu(keys,env):
   master,slave=pty.openpty()
   before=termios.tcgetattr(slave)
   p=subprocess.Popen([str(BINARY),'codex'],stdin=slave,stdout=slave,stderr=slave,env=env,cwd=self.base)
   self.children.append(p)
   output=b'';deadline=time.monotonic()+5
   try:
    while b'Enter' not in output and time.monotonic()<deadline:
     ready,_,_=select.select([master],[],[],0.1)
     if ready:output+=os.read(master,4096)
    self.assertIn(b'Enter',output)
    initial=output
    if keys is None:p.send_signal(signal.SIGTERM)
    else:os.write(master,keys)
    self.assertEqual(p.wait(timeout=5),0)
    after=termios.tcgetattr(slave)
    interactive_flags=termios.ICANON|termios.ECHO|termios.ISIG
    self.assertEqual(after[3]&interactive_flags,before[3]&interactive_flags)
    self.assertEqual(after[6][termios.VMIN],before[6][termios.VMIN])
    self.assertEqual(after[6][termios.VTIME],before[6][termios.VTIME])
    remaining=b''
    while select.select([master],[],[],0.05)[0]:remaining+=os.read(master,4096)
    return initial,remaining
   finally:os.close(master);os.close(slave)
  initial,redrawn=tty_menu(b'\x1b[A\r',dict(self.env,TERM='xterm-256color'))
  self.assertIn(b'\x1b[',initial)
  self.assertIn(b'\x1b[0J',redrawn)
  self.assertIn(b'>  1  personal',redrawn)
  self.assertEqual(self.state()['active']['codex'],'personal')
  tty_menu(b'\x1b[B\r',dict(self.env,TERM='xterm-256color'))
  self.assertEqual(self.state()['active']['codex'],'work')
  plain,_=tty_menu(b'q',dict(self.env,TERM='xterm-256color',NO_COLOR='1'))
  self.assertNotIn(b'\x1b[',plain)
  tty_menu(b'\x03',dict(self.env,TERM='xterm-256color'))
  tty_menu(None,dict(self.env,TERM='xterm-256color'))
  self.assertEqual(self.state()['active']['codex'],'work')
  self.run_ais('codex',input='1\n')
  self.assertEqual(self.state()['active']['codex'],'personal')
 def test_menu_selection_immediately_launches_selected_cli(self):
  self.run_ais('add','agy','google01')
  self.run_ais('add','codex','work')
  agy_root=str(self.home/'.ais/profiles'/next(x['id'] for x in self.state()['profiles'] if x['provider']=='agy'))
  work_root=str(self.home/'.ais/profiles'/next(x['id'] for x in self.state()['profiles'] if x['provider']=='codex'))

  # Non-TTY menu selection on `ais` immediately execs the chosen provider CLI.
  p=self.run_ais(input='1\n')
  launched=json.loads(p.stdout)
  self.assertEqual(Path(launched['root']).resolve(),Path(agy_root).resolve())
  self.assertEqual(self.state()['active']['agy'],'google01')

  # TTY arrow selection on `ais` launches the chosen CLI and restores TTY first.
  master,slave=pty.openpty()
  try:
   proc=subprocess.Popen([str(BINARY)],stdin=slave,stdout=slave,stderr=slave,env=dict(self.env,TERM='xterm-256color'),cwd=self.base)
   self.children.append(proc)
   output=b'';deadline=time.monotonic()+5
   while b'Enter' not in output and time.monotonic()<deadline:
    ready,_,_=select.select([master],[],[],0.1)
    if ready:output+=os.read(master,4096)
   self.assertIn(b'Enter',output)
   # Initially on agy/google01 (index 0); move down twice to codex/work (index 2) and press Enter.
   os.write(master,b'\x1b[B\x1b[B\r')
   after=b'';deadline=time.monotonic()+5
   while time.monotonic()<deadline:
    if select.select([master],[],[],0.05)[0]:after+=os.read(master,4096)
    elif proc.poll() is not None:break
   self.assertEqual(proc.wait(timeout=2),0)
   while select.select([master],[],[],0.05)[0]:after+=os.read(master,4096)
  finally:
   os.close(master);os.close(slave)
  self.assertIn(work_root.encode(),after)
  self.assertEqual(self.state()['active']['codex'],'work')

  # Selecting Original CLI in `ais codex` ignores inherited managed CODEX_HOME and launches default.
  inherited=dict(self.env,CODEX_HOME=work_root)
  default_run=self.run_ais('codex',env=inherited,input='2\n')
  self.assertEqual(Path(json.loads(default_run.stdout)['root']).resolve(),self.home.resolve())
  self.assertNotIn('codex',self.state()['active'])
 def test_interactive_usage_and_manage_from_main_menu(self):
  self.run_ais('add','agy','google01')
  self.run_ais('add','codex','work')
  agy_root=str(self.home/'.ais/profiles'/next(x['id'] for x in self.state()['profiles'] if x['provider']=='agy'))
  master,slave=pty.openpty()
  before=termios.tcgetattr(slave)
  output=b''
  def read_until(marker):
   nonlocal output
   deadline=time.monotonic()+10
   while marker not in output and time.monotonic()<deadline:
    ready,_,_=select.select([master],[],[],0.1)
    if ready:output+=os.read(master,4096)
   self.assertIn(marker,output)
  try:
   proc=subprocess.Popen([str(BINARY)],stdin=slave,stdout=slave,stderr=slave,env=dict(self.env,TERM='xterm-256color'),cwd=self.base)
   self.children.append(proc)
   read_until(b'u usage  a add  m manage')
   self.assertIn(b'ACTIONS',output)
   self.assertIn(b'Check usage',output)

   # Open interactive Usage with 'u', refresh with 'r', then return to main menu with 'b'.
   output=b''
   os.write(master,b'u')
   read_until(b'Enter/b back  r refresh  q quit:')
   self.assertIn(b'AIS  USAGE',output)
   self.assertIn(b'google01',output)
   output=b''
   os.write(master,b'r')
   read_until(b'Enter/b back  r refresh  q quit:')
   self.assertIn(b'AIS  USAGE',output)
   output=b''
   os.write(master,b'b')
   read_until(b'AIS  Select account')

   # Open Manage accounts with 'm', run Doctor (5), go back ('b'), then select agy/google01 (1 + Enter).
   output=b''
   os.write(master,b'm')
   read_until(b'Doctor (diagnostics)')
   output=b''
   os.write(master,b'5\r')
   read_until(b'Enter/b back  q quit:')
   self.assertIn(b'OK private state:',output)
   output=b''
   os.write(master,b'b')
   read_until(b'AIS  Select account')
   output=b''
   os.write(master,b'1\r')
   self.assertEqual(proc.wait(timeout=5),0)
   after=termios.tcgetattr(slave)
   interactive_flags=termios.ICANON|termios.ECHO|termios.ISIG
   self.assertEqual(after[3]&interactive_flags,before[3]&interactive_flags)
   while select.select([master],[],[],0.05)[0]:output+=os.read(master,4096)
  finally:
   os.close(master);os.close(slave)
  self.assertIn(agy_root.encode(),output)
  self.assertEqual(self.state()['active']['agy'],'google01')
 def test_unified_login_lists_relogin_link_and_new_oauth(self):
  ext_3=self.home/'.codex-account-3';ext_3.mkdir(mode=0o755)
  (ext_3/'auth.json').write_text('FIXTURE-CODEX-3');(ext_3/'auth.json').chmod(0o600)
  (ext_3/'fixture-auth').write_text('FIXTURE-CODEX-3');(ext_3/'fixture-auth').chmod(0o600)
  (self.home/'.zshrc').write_text('alias codex3=\'CODEX_HOME="$HOME/.codex-account-3" codex\'\n')
  self.run_ais('add','codex','work')
  # 1=Re-login: codex / work, 2=Link existing: codex / codex3, 3=Sign in new account
  p=self.run_ais('login',input='2\n\n')
  self.assertIn('AIS  Login / Add account',p.stderr)
  self.assertIn('Re-login: codex / work',p.stderr)
  self.assertIn('Link existing: codex / codex3',p.stderr)
  self.assertIn('Sign in new account (official OAuth)',p.stderr)
  names={(x['provider'],x['name']) for x in self.state()['profiles']}
  self.assertEqual(names,{('codex','work'),('codex','codex3')})
  # Sign in new account via `ais login` (option 3 -> provider 2=claude -> name max01)
  self.run_ais('login',input='3\n2\nmax01\n')
  names={(x['provider'],x['name']) for x in self.state()['profiles']}
  self.assertIn(('claude','max01'),names)
 def test_add_menu_arrow_restores_terminal_before_profile_prompt(self):
  master,slave=pty.openpty()
  p=subprocess.Popen([str(BINARY),'add'],stdin=slave,stdout=slave,stderr=slave,env=dict(self.env,TERM='xterm-256color'),cwd=self.base)
  self.children.append(p)
  output=b''
  def read_until(marker):
   nonlocal output
   deadline=time.monotonic()+5
   while marker not in output and time.monotonic()<deadline:
    ready,_,_=select.select([master],[],[],0.1)
    if ready:output+=os.read(master,4096)
   self.assertIn(marker,output)
  try:
   read_until(b'Enter')
   os.write(master,b'\x1b[B\r')
   read_until(b'Profile name')
   os.write(master,b'max02\r')
   self.assertEqual(p.wait(timeout=5),0)
  finally:
   os.close(master);os.close(slave)
  self.assertEqual(self.state()['active']['claude'],'max02')
 def test_corrupt_state_fail_closed_and_secrets_not_in_errors(self):
  self.run_ais('add','codex','work')
  (self.home/'.ais/state.json').write_text('{"version":1,"secret":"NEVER-LOG-THIS"}')
  p=self.run_ais('ls',ok=False);self.assertNotIn('NEVER-LOG-THIS',p.stderr)
  self.assertNotEqual(self.native_run().returncode,0)
 def test_override_is_rejected_without_leaking_secret(self):
  self.run_ais('add','claude','max01')
  e=dict(self.env,ANTHROPIC_API_KEY='DO-NOT-PRINT-ME')
  p=subprocess.run([str(self.shims/'claude')],env=e,input='',capture_output=True,text=True,timeout=20)
  self.assertNotEqual(p.returncode,0);self.assertNotIn('DO-NOT-PRINT-ME',p.stdout+p.stderr)
 def test_kill_during_login_does_not_commit(self):
  self.run_ais('add','codex','work');before=self.state();marker=self.base/'ready'
  p=subprocess.Popen([str(BINARY),'login','codex','work'],env=dict(self.env,WAIT_LOGIN=str(marker)),stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,start_new_session=True);self.children.append(p)
  deadline=time.monotonic()+5
  while not marker.exists() and time.monotonic()<deadline:time.sleep(0.01)
  self.assertTrue(marker.exists());os.killpg(p.pid,signal.SIGKILL);p.wait()
  self.assertEqual(self.state(),before);self.run_ais('ls')
 def test_exec_preserves_pid_and_signal(self):
  p=subprocess.Popen([str(self.shims/'codex'),'--signal'],env=self.env,stdout=subprocess.PIPE,text=True);self.children.append(p)
  self.assertEqual(p.stdout.readline().strip(),'ready');p.send_signal(signal.SIGTERM)
  self.assertEqual(p.wait(timeout=5),-signal.SIGTERM)
  p=subprocess.Popen([str(self.shims/'codex')],env=self.env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,text=True);self.children.append(p)
  result=json.loads(p.communicate(timeout=5)[0]);self.assertEqual(result['pid'],p.pid)
 def test_default_restores_and_agy_safe(self):
  self.run_ais('add','codex','work');self.run_ais('codex','default')
  self.assertEqual(json.loads(self.native_run().stdout)['root'],str(self.home))
  self.run_ais('add','agy','google01');self.assertEqual(len(self.state()['profiles']),2)
  self.run_ais('doctor','--auth')
 def test_agy_uses_private_native_root_and_retains_running_session(self):
  self.run_ais('add','agy','google01')
  p=subprocess.run([str(self.shims/'agy'),'with space'],env=self.env,input='native input',capture_output=True,text=True,timeout=10)
  self.assertEqual(p.returncode,0,p.stderr);one=json.loads(p.stdout);self.assertEqual(one['args'],['with space']);self.assertEqual(one['stdin'],'native input')
  self.assertEqual(one['home'],str(self.home));self.assertTrue(Path(one['root'],'antigravity-oauth-token').exists())
  acp=subprocess.run([str(self.shims/'agy'),'acp','--stdio'],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(acp.returncode,0,acp.stderr);self.assertEqual(json.loads(acp.stdout)['root'],one['root'])
  self.run_ais('add','agy','google02');self.run_ais('agy','google02')
  other=subprocess.run([str(self.shims/'agy')],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(other.returncode,0,other.stderr);two=json.loads(other.stdout)
  self.assertNotEqual(one['root'],two['root'])
  self.run_ais('rm','agy','google01');self.assertTrue(Path(one['root'],'antigravity-oauth-token').exists())
  self.run_ais('agy','default')
  plain=subprocess.run([str(self.shims/'agy'),'with space'],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(plain.returncode,0,plain.stderr);self.assertEqual(json.loads(plain.stdout)['root'],str(self.home))
 def test_agy_rejects_auth_and_directory_overrides(self):
  self.run_ais('add','agy','google01')
  for extra in [{'GOOGLE_API_KEY':'DO-NOT-LOG'},{'GEMINI_HOME':'/other'}]:
   p=subprocess.run([str(self.shims/'agy')],env=dict(self.env,**extra),input='',capture_output=True,text=True,timeout=10)
   self.assertNotEqual(p.returncode,0);self.assertNotIn('DO-NOT-LOG',p.stdout+p.stderr)
  p=subprocess.run([str(self.shims/'agy'),'--app_data_dir=shared'],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertNotEqual(p.returncode,0);self.assertIn('directory override',p.stderr)
  inherited=self.state()['profiles'][0]['id'];root=str(self.home/'.ais/profiles'/inherited)
  self.run_ais('rm','agy','google01')
  p=subprocess.run([str(self.shims/'agy')],env=dict(self.env,AIS_AGY_PROFILE_ROOT=root),input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(p.returncode,0,p.stderr);self.assertEqual(json.loads(p.stdout)['root'],root)

 def test_agy_version_change_blocks_managed_launch(self):
  self.run_ais('add','agy','google01')
  path=self.native/'agy'
  orig=path.read_text()
  path.write_text(orig.replace("'1.5.27' if name=='agy'","'1.5.28' if name=='agy'"));path.chmod(0o700)
  p=subprocess.run([str(self.shims/'agy')],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(p.returncode,0,p.stderr)
  self.run_ais('doctor','--auth')
  path.write_text(orig.replace("'1.5.27' if name=='agy'","'1.5.26' if name=='agy'"));path.chmod(0o700)
  p=subprocess.run([str(self.shims/'agy')],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertNotEqual(p.returncode,0);self.assertIn('older than the AIS verified baseline',p.stderr)
  self.run_ais('doctor','--auth',ok=False)

 def test_detect_and_link_existing_agy_launcher_without_token_copy(self):
  appdir=self.home/'.gemini/antigravity-cli-2';appdir.mkdir(parents=True,mode=0o700)
  token=appdir/'antigravity-oauth-token';token.write_text('EXISTING-FIXTURE-CREDENTIAL');token.chmod(0o600)
  wrapper=self.native/'agy2';wrapper.write_text('#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec '+str(self.native/'agy')+' --app_data_dir=antigravity-cli-2 "$@"\n');wrapper.chmod(0o700)
  self.assertIn('Detected AI:',self.run_ais('ls').stdout)
  self.assertIn('agy2',self.run_ais('doctor').stdout)
  self.run_ais('add','agy','agy2')
  p=subprocess.run([str(self.shims/'agy')],env=self.env,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(p.returncode,0,p.stderr);self.assertEqual(json.loads(p.stdout)['root'],str(appdir))
  self.assertEqual(token.read_text(),'EXISTING-FIXTURE-CREDENTIAL')
  profile=next(x for x in self.state()['profiles'] if x['provider']=='agy')
  self.assertFalse((self.home/'.ais/profiles'/profile['id']/'antigravity-oauth-token').exists())
  self.run_ais('rm','agy','agy2');self.assertTrue(token.exists())

 def test_usage_reads_managed_and_linked_accounts_without_switching(self):
  self.run_ais('add','agy','google01')
  appdir=self.home/'.gemini/antigravity-cli-2';appdir.mkdir(parents=True,mode=0o700)
  token=appdir/'antigravity-oauth-token';token.write_text('EXISTING-FIXTURE-CREDENTIAL');token.chmod(0o600)
  wrapper=self.native/'agy2';wrapper.write_text('#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec '+str(self.native/'agy')+' --app_data_dir=antigravity-cli-2 "$@"\n');wrapper.chmod(0o700)
  self.run_ais('add','agy','agy2')
  before=self.state()
  result=self.run_ais('usage')
  for item in ('google01','agy2','25.0%','75.0%','Gemini','5H LEFT','WEEK LEFT','CODEX','CLAUDE CODE'):
   self.assertIn(item,result.stdout)
  self.assertEqual(self.state(),before)
  self.assertEqual(token.read_text(),'EXISTING-FIXTURE-CREDENTIAL')

 def test_usage_colors_tty_and_respects_no_color(self):
  self.run_ais('add','agy','google01')
  def tty_usage(extra):
   master,slave=pty.openpty()
   try:
    p=subprocess.Popen([str(BINARY),'usage'],stdin=slave,stdout=slave,stderr=slave,env=dict(self.env,TERM='xterm-256color',**extra),cwd=self.base)
    self.children.append(p)
    output=b'';deadline=time.monotonic()+20
    while time.monotonic()<deadline:
     if select.select([master],[],[],0.1)[0]:
      try:output+=os.read(master,4096)
      except OSError:break
     elif p.poll() is not None:break
    self.assertEqual(p.wait(timeout=2),0)
    return output
   finally:
    os.close(master)
    if slave is not None:os.close(slave)
  colored=tty_usage({})
  self.assertIn(b'\x1b[1;34mAIS  USAGE',colored)
  self.assertIn(b'\x1b[1;35m',colored)
  self.assertIn(b'\x1b[1;32m',colored)
  self.assertIn(b'google01 *',colored)
  plain=tty_usage({'NO_COLOR':'1'})
  self.assertNotIn(b'\x1b[',plain)
  self.assertNotIn('\x1b[',self.run_ais('usage').stdout)

 def test_usage_reads_codex_profiles_and_default(self):
  default_codex=self.home/'.codex';default_codex.mkdir(mode=0o700)
  (default_codex/'fixture-auth').write_text('FIXTURE-CODEX-DEFAULT');(default_codex/'fixture-auth').chmod(0o600)
  default_out=self.run_ais('usage').stdout
  for item in ('CODEX  1 accounts','Original CLI *','90.0%','78.0%'):
   self.assertIn(item,default_out)
  self.run_ais('add','codex','work')
  self.run_ais('add','codex','personal')
  before=self.state()
  out=self.run_ais('usage').stdout
  for item in ('CODEX  2 accounts','work *','personal','65.0%','78.0%','CLAUDE CODE'):
   self.assertIn(item,out)
  self.assertNotIn('Original CLI *',out)
  self.assertEqual(self.state(),before)

 def test_usage_discovers_and_links_external_codex_accounts(self):
  ext_b=self.home/'.codex-account-b';ext_b.mkdir(mode=0o755)
  (ext_b/'auth.json').write_text('FIXTURE-CODEX-B');(ext_b/'auth.json').chmod(0o600)
  (ext_b/'fixture-auth').write_text('FIXTURE-CODEX-B');(ext_b/'fixture-auth').chmod(0o600)
  ext_3=self.home/'.codex-account-3';ext_3.mkdir(mode=0o755)
  (ext_3/'auth.json').write_text('FIXTURE-CODEX-3');(ext_3/'auth.json').chmod(0o600)
  (ext_3/'fixture-auth').write_text('FIXTURE-CODEX-3');(ext_3/'fixture-auth').chmod(0o600)
  (self.home/'.zshrc').write_text('alias codex2=\'CODEX_HOME="$HOME/.codex-account-b" codex\'\nalias codex3=\'CODEX_HOME="$HOME/.codex-account-3" codex\'\n')
  self.run_ais('add','codex','client_b','--from',str(ext_b))
  ls_out=self.run_ais('ls').stdout
  for item in ('Accounts (1)','1 unlinked','CODEX','client_b','Original CLI','codex3','unlinked'):
   self.assertIn(item,ls_out)
  out=self.run_ais('usage').stdout
  for item in ('CODEX  2 accounts','client_b *','codex3 (unlinked)'):
   self.assertIn(item,out)
  self.assertNotIn('codex2 (unlinked)',out)
  p=json.loads(self.native_run().stdout)
  self.assertEqual(os.path.realpath(p['root']),os.path.realpath(str(ext_b)))

 def test_shows_actual_logged_in_account_identities(self):
  import base64
  def make_jwt(email):
   h=base64.urlsafe_b64encode(b'{"alg":"RS256"}').decode().rstrip('=')
   p=base64.urlsafe_b64encode(json.dumps({'email':email}).encode()).decode().rstrip('=')
   return f'{h}.{p}.sig'
  self.run_ais('add','codex','work')
  work_id=next(x['id'] for x in self.state()['profiles'] if x['provider']=='codex')
  work_auth=self.home/'.ais/profiles'/work_id/'auth.json'
  work_auth.write_text(json.dumps({'tokens':{'id_token':make_jwt('work.real@company.com')}}));work_auth.chmod(0o600)
  (self.home/'.ais/profiles'/work_id/'fixture-auth').write_text('ok');(self.home/'.ais/profiles'/work_id/'fixture-auth').chmod(0o600)
  default_codex=self.home/'.codex';default_codex.mkdir(mode=0o700)
  (default_codex/'auth.json').write_text(json.dumps({'tokens':{'id_token':make_jwt('default.real@gmail.com')}}));(default_codex/'auth.json').chmod(0o600)
  (default_codex/'fixture-auth').write_text('ok');(default_codex/'fixture-auth').chmod(0o600)
  if sys.platform=='darwin':
   self.run_ais('add','agy','google01')
   agy_id=next(x['id'] for x in self.state()['profiles'] if x['provider']=='agy')
   agy_tok=self.home/'.ais/profiles'/agy_id/'antigravity-oauth-token'
   agy_tok.write_text(json.dumps({'id_token_email':'agy.real@gmail.com'}));agy_tok.chmod(0o600)
  menu_out=self.run_ais(input='q\n').stderr
  self.assertIn('work.real@company.com',menu_out)
  self.assertIn('default.real@gmail.com',menu_out)
  ls_out=self.run_ais('ls').stdout
  self.assertIn('work.real@company.com',ls_out)
  self.assertIn('default.real@gmail.com',ls_out)
  usage_out=self.run_ais('usage').stdout
  self.assertIn('work *  ·  work.real@company.com',usage_out)
  self.assertIn('Original CLI (unlinked)  ·  default.real@gmail.com',usage_out)
  if sys.platform=='darwin':
   self.assertIn('agy.real@gmail.com',menu_out)
   self.assertIn('agy.real@gmail.com',usage_out)
  doc_out=self.run_ais('doctor').stdout
  self.assertNotIn('work.real@company.com',doc_out)
  self.assertNotIn('agy.real@gmail.com',doc_out)

 def test_nested_launch_keeps_parent_profile(self):
  self.run_ais('add','codex','work');root_a=json.loads(self.native_run().stdout)['root']
  self.run_ais('add','codex','personal');self.run_ais('codex','personal')
  inherited=dict(self.env,CODEX_HOME=root_a)
  p=subprocess.run([str(self.shims/'codex')],env=inherited,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(p.returncode,0,p.stderr);self.assertEqual(json.loads(p.stdout)['root'],root_a)
  self.run_ais('rm','codex','work');self.run_ais('codex','default')
  p=subprocess.run([str(self.shims/'codex')],env=inherited,input='',capture_output=True,text=True,timeout=10)
  self.assertEqual(p.returncode,0,p.stderr);self.assertEqual(json.loads(p.stdout)['root'],root_a)
 def test_kernel_lock_recovers_after_crash(self):
  self.run_ais('add','codex','work')
  code="import fcntl,sys,time; f=open(sys.argv[1],'r+'); fcntl.flock(f,fcntl.LOCK_EX); print('locked',flush=True); time.sleep(30)"
  p=subprocess.Popen([sys.executable,'-c',code,str(self.home/'.ais/state.lock')],stdout=subprocess.PIPE,text=True);self.children.append(p)
  self.assertEqual(p.stdout.readline().strip(),'locked');p.kill();p.wait()
  self.run_ais('codex','work');self.assertEqual(self.state()['active']['codex'],'work')
 def test_killed_writes_leave_parseable_registry(self):
  self.run_ais('add','codex','work')
  for i in range(12):
   p=subprocess.Popen([str(BINARY),'codex','work' if i%2 else 'default'],env=self.env,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
   time.sleep(i/2000)
   if p.poll() is None:p.kill()
   p.wait();self.assertEqual(self.state()['version'],1)
  self.run_ais('codex','work')
 def test_install_uninstall_round_trip(self):
  prefix=self.base/"install space's";env=dict(self.env,AIS_INSTALL_DIR=str(prefix),SHELL='/bin/zsh')
  rc=self.home/'.zshrc';original='export AIS_USER_SENTINEL=1\n';rc.write_text(original)
  native_before=hashlib.sha256((self.native/'codex').read_bytes()).digest()
  for _ in range(2):subprocess.run(['sh',str(ROOT/'scripts/install.sh'),str(BINARY)],env=env,check=True,capture_output=True,text=True,timeout=20)
  self.assertEqual(rc.read_text().count('AIS_MANAGED_PATH'),1)
  p=subprocess.run(['zsh','-ic','command -v ais'],env=env,capture_output=True,text=True,timeout=20)
  self.assertEqual(p.returncode,0,p.stderr);self.assertEqual(p.stdout.strip(),str(prefix/'bin/ais'))
  self.assertTrue((prefix/'bin/codex').is_symlink())
  for shell in ['bash','zsh']:
   p=subprocess.run([shell,'-c','. "$1"; ais --version; codex --exit 23','ais-test',str(prefix/'env.sh')],env=env,capture_output=True,text=True,timeout=20)
   self.assertEqual(p.returncode,23,p.stderr);self.assertIn('ais 0.1',p.stdout)
  rc.write_text(rc.read_text()+'export AIS_USER_LATER=1\n')
  subprocess.run(['sh',str(ROOT/'scripts/uninstall.sh')],env=env,check=True,capture_output=True,text=True,timeout=20)
  self.assertFalse((prefix/'bin/ais').exists());self.assertEqual(hashlib.sha256((self.native/'codex').read_bytes()).digest(),native_before)
  self.assertEqual(rc.read_text(),original+'export AIS_USER_LATER=1\n')
  outside=self.base/'external-zshrc';outside.write_text('untouched\n')
  rc.unlink();rc.symlink_to(outside)
  attempt=subprocess.run(['sh',str(ROOT/'scripts/install.sh'),str(BINARY)],env=env,capture_output=True,text=True,timeout=20)
  self.assertNotEqual(attempt.returncode,0)
  self.assertEqual(outside.read_text(),'untouched\n')
  self.assertFalse(prefix.exists())
 def test_remove_menu_includes_and_logs_out_original_cli(self):
  self.run_ais('add','codex','work')
  default_codex=self.home/'.codex/auth.json'
  default_codex.parent.mkdir(parents=True,exist_ok=True)
  default_codex.write_text(json.dumps({'email':'orig.codex@example.com'}));default_codex.chmod(0o600)
  p=self.run_ais('rm',input='2\n')
  self.assertIn('codex / work',p.stderr)
  self.assertIn('codex / Original CLI · orig.codex@example.com (logout native)',p.stderr)
  self.assertIn('Logged out Original CLI for codex',p.stdout)
  self.assertFalse(default_codex.exists())
  self.assertEqual(len(self.state()['profiles']),1)
 def test_json_current_completion_and_gc(self):
  self.run_ais('add','codex','work')
  ls_data=json.loads(self.run_ais('ls','--json').stdout)
  self.assertEqual(ls_data['registeredCount'],1)
  self.assertEqual(ls_data['active']['codex'],'work')
  self.assertEqual(self.run_ais('current','codex').stdout.strip(),'work')
  cur_all=json.loads(self.run_ais('current','--json').stdout)
  self.assertEqual(cur_all['codex'],'work')
  self.assertEqual(cur_all['claude'],'default')
  self.assertIn('#compdef ais',self.run_ais('completion','zsh').stdout)
  usage_data=json.loads(self.run_ais('usage','--json').stdout)
  self.assertEqual(usage_data['accounts'][0]['provider'],'codex')
  self.assertEqual(usage_data['accounts'][0]['name'],'work')
  self.run_ais('rm','codex','work')
  dry=json.loads(self.run_ais('gc','--json').stdout)
  self.assertEqual(dry['totalCount'],1)
  self.assertTrue(dry['dryRun'])
  cleaned=json.loads(self.run_ais('gc','--yes','--json').stdout)
  self.assertEqual(cleaned['deletedCount'],1)
  self.assertEqual(json.loads(self.run_ais('gc','--json').stdout)['totalCount'],0)
  self.run_ais('opencode','--best',ok=False)
  if sys.platform=='darwin':
   appdir=self.home/'.gemini/antigravity-cli-2';appdir.mkdir(parents=True,mode=0o700)
   token=appdir/'antigravity-oauth-token';token.write_text('EXISTING-FIXTURE-CREDENTIAL');token.chmod(0o600)
   wrapper=self.native/'agy2';wrapper.write_text('#!/usr/bin/env zsh\nexport AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1\nexec '+str(self.native/'agy')+' --app_data_dir=antigravity-cli-2 "$@"\n');wrapper.chmod(0o700)
   self.run_ais('add','agy','agy2')
   self.run_ais('add','agy','google01')
   self.assertEqual(self.state()['active']['agy'],'agy2')
   best_out=self.run_ais('agy','--best').stdout
   self.assertIn('Selected google01',best_out)
   self.assertEqual(self.state()['active']['agy'],'google01')
 def test_run_env_aisrc_and_sync(self):
  self.run_ais('add','codex','global_p')
  self.run_ais('add','codex','proj_p')
  self.run_ais('codex','global_p')
  # ais run executes proj_p once without changing global selection.
  run_res=subprocess.run([str(BINARY),'run','codex','proj_p','--','--flag'],env=self.env,input='',text=True,capture_output=True,timeout=10,cwd=self.base)
  self.assertEqual(run_res.returncode,0,run_res.stderr)
  proj_id=next(x['id'] for x in self.state()['profiles'] if x['name']=='proj_p')
  self.assertEqual(json.loads(run_res.stdout)['root'],str(self.home/'.ais/profiles'/proj_id))
  self.assertEqual(json.loads(run_res.stdout)['args'],['--flag'])
  self.assertEqual(self.state()['active']['codex'],'global_p')
  # ais env prints export line.
  self.assertIn('export CODEX_HOME=',self.run_ais('env','codex','proj_p').stdout)
  # .aisrc in project subdir overrides global selection without mutating state.json.
  proj_dir=self.home/'repo'/'sub';proj_dir.mkdir(parents=True)
  pin_res=subprocess.run([str(BINARY),'pin','codex','proj_p'],env=self.env,text=True,capture_output=True,timeout=10,cwd=self.home/'repo')
  self.assertEqual(pin_res.returncode,0,pin_res.stderr)
  shim_res=subprocess.run([str(self.shims/'codex')],env=self.env,input='',text=True,capture_output=True,timeout=10,cwd=proj_dir)
  self.assertEqual(shim_res.returncode,0,shim_res.stderr)
  self.assertEqual(json.loads(shim_res.stdout)['root'],str(self.home/'.ais/profiles'/proj_id))
  # Missing profile in .aisrc fails closed.
  (self.home/'repo'/'.aisrc').write_text('codex=nonexistent\n')
  fail_res=subprocess.run([str(self.shims/'codex')],env=self.env,input='',text=True,capture_output=True,timeout=10,cwd=proj_dir)
  self.assertNotEqual(fail_res.returncode,0)
  # ais sync copies config from default without copying auth.json.
  def_codex=self.home/'.codex';def_codex.mkdir(mode=0o700)
  (def_codex/'config.toml').write_text('model = "gpt-5"\n');(def_codex/'config.toml').chmod(0o600)
  (def_codex/'auth.json').write_text('DEFAULT-SECRET');(def_codex/'auth.json').chmod(0o600)
  sync_rep=json.loads(self.run_ais('sync','codex','proj_p','--json').stdout)
  self.assertEqual(sync_rep['results'][0]['copied'],['config.toml'])
  self.assertEqual((self.home/'.ais/profiles'/proj_id/'config.toml').read_text(),'model = "gpt-5"\n')
  self.assertFalse((self.home/'.ais/profiles'/proj_id/'auth.json').exists())
 def test_claude_from_linking_and_discovery(self):
  ext_c=self.home/'.claude-team';ext_c.mkdir(mode=0o700)
  (ext_c/'.credentials.json').write_text('FIXTURE-CLAUDE-TEAM');(ext_c/'.credentials.json').chmod(0o600)
  (ext_c/'fixture-auth').write_text('ok');(ext_c/'fixture-auth').chmod(0o600)
  (ext_c/'.claude.json').write_text(json.dumps({'oauthAccount':{'emailAddress':'team@claude.ai'}}));(ext_c/'.claude.json').chmod(0o600)
  ls_before=self.run_ais('ls').stdout
  self.assertIn('claude-team',ls_before)
  self.run_ais('add','claude','team','--from',str(ext_c))
  self.run_ais('claude','team')
  p=subprocess.run([str(self.shims/'claude')],env=self.env,input='',text=True,capture_output=True,timeout=10,cwd=self.base)
  self.assertEqual(p.returncode,0,p.stderr)
  self.assertEqual(os.path.realpath(json.loads(p.stdout)['root']),os.path.realpath(str(ext_c)))
  self.run_ais('rm','claude','team')
  self.assertEqual((ext_c/'.credentials.json').read_text(),'FIXTURE-CLAUDE-TEAM')
 def test_claude_usage_pty_statusline_and_best(self):
  self.run_ais('add','claude','clow')
  self.run_ais('add','claude','chigh')
  st=self.state()
  id_low=next(x['id'] for x in st['profiles'] if x['provider']=='claude' and x['name']=='clow')
  id_high=next(x['id'] for x in st['profiles'] if x['provider']=='claude' and x['name']=='chigh')
  root_low=self.home/'.ais/profiles'/id_low
  root_high=self.home/'.ais/profiles'/id_high
  (root_low/'fixture-auth').write_text('USED=80\n')
  (root_high/'fixture-auth').write_text('USED=10\n')
  usage_txt=self.run_ais('usage').stdout
  self.assertIn('CLAUDE CODE',usage_txt)
  self.assertIn('90.0%',usage_txt)
  self.assertIn('20.0%',usage_txt)
  best_out=self.run_ais('claude','--best').stdout
  self.assertIn('Selected chigh',best_out)
  self.assertEqual(self.state()['active']['claude'],'chigh')
  # Verify statusLine telemetry updates snapshot cleanly.
  sl_env=dict(self.env,CLAUDE_CONFIG_DIR=str(root_low))
  p=subprocess.run([str(BINARY),'__claude-statusline'],env=sl_env,input=json.dumps({'rate_limits':{'five_hour':{'used_percentage':5,'resets_at':1797429316},'seven_day':{'used_percentage':15,'resets_at':1797529316}}}),text=True,capture_output=True,timeout=10,cwd=self.base)
  self.assertEqual(p.returncode,0,p.stderr)
  best_after=self.run_ais('claude','--best').stdout
  self.assertIn('Selected clow',best_after)

if __name__=='__main__':unittest.main(verbosity=2)
