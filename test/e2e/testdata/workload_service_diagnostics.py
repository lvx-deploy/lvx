import json,re,subprocess
p=subprocess.run(['docker','logs','--tail','1000','lvx-srv'],stdout=subprocess.PIPE,stderr=subprocess.STDOUT,timeout=30)
s=p.stdout.decode('utf-8','replace').lower()
terms=['outofmemoryerror','cuda out of memory','traceback','loading safetensors','application startup complete','bfloat16']
percent=[int(x) for x in re.findall(r'([0-9]{1,3})%',s)[-10:] if int(x)<=100]
r=subprocess.run(['docker','inspect','-f','{{.State.Status}} {{.State.ExitCode}} {{.RestartCount}}','lvx-srv'],stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=10)
parts=r.stdout.decode('utf-8','replace').split()
state=parts[0] if len(parts)==3 and parts[0] in ('created','running','restarting','exited','dead','paused') else 'unknown'
nums=[int(x) if x.isdigit() else -1 for x in parts[1:3]] if len(parts)==3 else [-1,-1]
memory=0
for line in open('/proc/meminfo'):
 if line.startswith('MemAvailable:'): memory=int(line.split()[1])
print(json.dumps({'log_bytes':len(s),'markers':{x:s.count(x) for x in terms},'percentages':percent,'container_state':state,'exit_code':nums[0],'restart_count':nums[1],'mem_available_kib':memory},sort_keys=True))
