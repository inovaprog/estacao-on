const token=document.querySelector('meta[name="radio-token"]').content;
const $=id=>document.getElementById(id);
let state=null, devices=[], sendingGain=false, pendingGain=null, busy=false, pollErrors=0, localError='', clipUntil=0;
const meters={left:{peak:-60,hold:0},right:{peak:-60,hold:0}};
function percent(v){return Math.max(0,Math.min(100,(v+60)*100/60))}
function dbText(v){return v<=-59.9?'−∞':v.toFixed(1).replace('-', '−')}
async function api(path,body){
  const options={headers:{'X-Radio-Token':token}};
  if(body!==undefined){options.method='POST';options.headers['Content-Type']='application/json';options.body=JSON.stringify(body)}
  const res=await fetch('/api/'+path,options);
  const data=await res.json();
  if(!res.ok)throw new Error(data.error||'Não foi possível concluir a operação.');
  return data;
}
function setMeter(side,rms,peak,running) {
  const meter=meters[side],now=performance.now();
  if(!running){meter.peak=-60;meter.hold=0}
  else if(peak>=meter.peak){meter.peak=peak;meter.hold=now+500}
  else if(now>meter.hold){meter.peak=Math.max(peak,meter.peak-2)}
  $('fill-'+side).style.clipPath='inset(0 '+(100-percent(rms))+'% 0 0)';
  $('peak-'+side).style.left='calc('+percent(meter.peak)+'% - 1px)';
  $('peak-'+side).style.opacity=meter.peak<=-59.9?'0':'.85';
  $('read-'+side).textContent=dbText(rms);
  $('track-'+side).setAttribute('aria-valuenow',rms.toFixed(1));
}
function showGain(g){$('gain-value').textContent=(g>0?'+':'')+g.toFixed(1);$('gain').value=g}
function render(s){
  state=s;
  const running=s.running||s.autoActive, mode=s.running?s.mode:(s.autoActive?'stream':'idle');
  $('badge').dataset.mode=mode;
  $('status-label').textContent=mode==='monitor'?'Teste de áudio':mode==='stream'?(s.connected?'No ar':'Conectando'):'Pronto';
  setMeter('left',s.input.left,s.input.peakLeft,running);
  setMeter('right',s.input.right,s.input.peakRight,running);
  const out=Math.max(s.output.left,s.output.right);
  $('output-fill').style.width=percent(out)+'%';
  $('output-fill').style.background=out>-3?'var(--red)':out>-12?'var(--yellow)':'var(--green)';
  $('output-read').textContent=dbText(out)+' dBFS';
  if(s.clipping)clipUntil=performance.now()+1000;
  $('clipping').hidden=!running||performance.now()>clipUntil;
  if(!sendingGain&&pendingGain===null)showGain(s.gain);
  $('message').textContent=localError||(!s.ffmpegFound?'FFmpeg não encontrado. Instale-o ou coloque o executável junto ao Rádio Liderança.':s.message);
  $('message').classList.toggle('error',!!localError||!s.ffmpegFound||(!running&&s.message!=='Pronto para transmitir'&&s.message!=='Sessão encerrada'));
  $('device').disabled=running||busy;
  $('refresh').disabled=running||busy;
  $('stream').hidden=running;
  $('stop').hidden=!running;
  $('stop').disabled=busy;
  const source=devices.find(d=>d.id===$('device').value);
  $('stream-label').textContent=source?.driver==='test'?'Testar áudio':'Transmitir';
  $('stream').disabled=busy||!s.ffmpegFound||!source||(source.driver!=='test'&&!s.destinationConfigured&&!$('destination').value.trim());
  $('destination').disabled=running;
  $('quit').disabled=running||busy;
  $('autostart-panel').hidden=!s.autoSupported;
  $('autostart').checked=s.autoStart;
  $('autostart').disabled=busy||(!s.autoStart&&(!s.autoConfigured||!source||source.driver==='test'));
  $('destination-status').textContent=s.destinationConfigured?'Destino Icecast configurado.':'Nenhum destino Icecast configurado.';
  if(!s.destinationConfigured&&$('destination').value.trim()==='')$('destination-status').textContent+=' Informe a URL abaixo para transmitir.';
}
async function refreshDevices(refresh=false){
  busy=true;if(state)render(state);
  try{
    const old=$('device').value;
    const data=await api('devices'+(refresh?'?refresh=1':''));
    devices=data.devices.filter(d=>!(state?.autoSupported&&d.driver==='test'));
    $('device').replaceChildren();
    for(const d of devices){const o=document.createElement('option');o.value=d.id;o.textContent=d.name;$('device').append(o)}
    if(devices.some(d=>d.id===old))$('device').value=old;
    else if(data.preferredId&&devices.some(d=>d.id===data.preferredId))$('device').value=data.preferredId;
    else if(data.preferred&&devices.some(d=>d.id==='dshow:audio='+data.preferred))$('device').value='dshow:audio='+data.preferred;
    localError='';
  }catch(e){localError=e.message}
  finally{busy=false;if(state)render(state)}
}
async function updateGain(value){
  pendingGain=value;showGain(value);
  if(sendingGain)return;
  sendingGain=true;
  try{while(pendingGain!==null){const v=pendingGain;pendingGain=null;await api('gain',{gain:v})}}
  catch(e){localError=e.message;pendingGain=null}
  finally{sendingGain=false}
}
async function start(mode){
  busy=true;localError='';if(state)render(state);
  try{
    const body={mode,device:$('device').value,destination:mode==='stream'?$('destination').value:''};
    const s=await api('start',body);if(mode==='stream')$('destination').value='';render(s);
  }catch(e){localError=e.message}
  finally{busy=false;if(state)render(state)}
}
async function stop(){
  busy=true;localError='';if(state)render(state);
  try{render(await api('stop',{}))}catch(e){localError=e.message}
  finally{busy=false;if(state)render(state)}
}
$('gain').addEventListener('input',e=>updateGain(Number(e.target.value)));
$('reset-gain').addEventListener('click',()=>updateGain(0));
$('refresh').addEventListener('click',()=>refreshDevices(true));
$('stream').addEventListener('click',()=>start(devices.find(d=>d.id===$('device').value)?.driver==='test'?'monitor':'stream'));
$('stop').addEventListener('click',stop);
$('device').addEventListener('change',async()=>{localError='';try{await api('device',{device:$('device').value})}catch(e){localError=e.message}if(state)render(state)});
$('autostart').addEventListener('change',async e=>{busy=true;localError='';try{render(await api('autostart',{enabled:e.target.checked,device:$('device').value}))}catch(e){localError=e.message}finally{busy=false;if(state)render(state)}});
$('destination').addEventListener('input',()=>{if(state)render(state)});
let quitting=false;
$('quit').addEventListener('click',async()=>{
  try{await api('quit',{});quitting=true;$('status-label').textContent='Encerrado';$('badge').dataset.mode='offline';$('message').textContent='Aplicativo encerrado. Você pode fechar esta aba.';$('stream').disabled=true;$('refresh').disabled=true;$('quit').disabled=true;$('gain').disabled=true;$('reset-gain').disabled=true}
  catch(e){localError=e.message;if(state)render(state)}
});
async function poll(){
  if(quitting)return;
  try{const s=await api('status');pollErrors=0;render(s)}
  catch(e){if(++pollErrors>=3){$('badge').dataset.mode='offline';$('status-label').textContent='Desconectado';$('message').textContent='Não foi possível conectar ao aplicativo local.';$('stream').disabled=true;setMeter('left',-60,-60,false);setMeter('right',-60,-60,false)}}
  if(!quitting)setTimeout(poll,100);
}
poll();
refreshDevices();
