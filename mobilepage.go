package main

// mobilePage: the phone screen (served on the home network with the secret). Big, dark, one hand.
const mobilePage = `<!doctype html><html lang="ca"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<meta name="theme-color" content="#0c1311"><title>RiftMate</title>
<style>
:root{--bg:#0c1311;--panel:#141e1b;--fg:#e6eeeb;--muted:#8fa39c;--line:#26332f;--blue:#4b93ff;--orange:#ff8f3a;--ready:#2fc49c;color-scheme:dark}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.35 "Segoe UI",system-ui,sans-serif;padding:max(12px,env(safe-area-inset-top)) max(12px,env(safe-area-inset-right)) 24px max(12px,env(safe-area-inset-left))}
h1{font-size:1rem;margin:0 0 10px;display:flex;justify-content:space-between;color:var(--muted);font-weight:600}
.row{background:var(--panel);border:1px solid var(--line);border-radius:14px;padding:10px 12px;margin-bottom:8px;display:grid;grid-template-columns:1fr auto auto;gap:8px;align-items:center}
.n{font-weight:700;font-size:1.05rem}.n small{display:block;color:var(--muted);font-weight:500;font-size:.75rem}
button{border:0;border-radius:12px;min-width:92px;padding:12px 8px;font:700 1rem system-ui;background:#1d2a26;color:var(--ready);font-variant-numeric:tabular-nums}
button.run{background:color-mix(in srgb,var(--orange) 22%,#1d2a26);color:var(--orange)}button span{display:block;font-size:.7rem;color:var(--muted);font-weight:600}
.obj{display:flex;gap:8px;flex-wrap:wrap;margin:6px 0 12px}.obj div{background:var(--panel);border:1px solid var(--line);border-radius:10px;padding:6px 10px;font-variant-numeric:tabular-nums}
.empty{color:var(--muted);text-align:center;margin-top:30vh}
.cs{background:var(--panel);border:1px solid var(--line);border-radius:16px;padding:12px;margin-bottom:12px}
.cs h2{margin:0 0 8px;font-size:1.1rem;display:flex;justify-content:space-between;align-items:baseline}.cs h2 small{color:var(--orange);font-variant-numeric:tabular-nums}
.big{display:flex;gap:10px}.big button{flex:1;padding:18px 8px;font-size:1.15rem}.acc{background:#1f8f6e;color:#fff}.dec{background:#3a2323;color:#ff9a9a}
.tm{display:flex;gap:6px;margin:6px 0;align-items:center;flex-wrap:wrap}.tm img,.tm i{width:34px;height:34px;border-radius:8px;background:#0008;display:inline-block}.tm img.h{opacity:.5}.tm img.me{outline:2px solid var(--orange)}.tm .x{filter:grayscale(1) brightness(.6)}
.tm b{font-size:.7rem;color:var(--muted);width:44px}
#q{width:100%;padding:12px;border-radius:12px;border:1px solid var(--line);background:#0c1311;color:var(--fg);font-size:1rem;margin:6px 0}
.gr{display:grid;grid-template-columns:repeat(auto-fill,minmax(64px,1fr));gap:6px;max-height:46vh;overflow:auto}
.gr button{min-width:0;padding:4px;background:none;color:var(--muted);font-size:.66rem;font-weight:600;border:2px solid transparent}.gr button img{width:100%;aspect-ratio:1;border-radius:10px;display:block}
.gr button.sel{border-color:var(--orange);color:var(--fg)}
.lock{width:100%;margin-top:8px;padding:16px;font-size:1.1rem;background:var(--orange);color:#1a0f05}.lock:disabled{opacity:.4}
.sp{display:flex;gap:8px;margin:6px 0}.sp select{flex:1;padding:10px;border-radius:10px;background:#0c1311;color:var(--fg);border:1px solid var(--line);font-size:1rem}
.pg{display:flex;flex-direction:column;gap:6px}.pg button{text-align:left;background:#1d2a26;color:var(--fg);font-weight:600}.pg button.cur{outline:2px solid var(--ready)}
.msg{color:var(--muted);font-size:.85rem;margin:6px 0 0}

</style></head><body>
<h1><span>RiftMate</span><span id="t"></span></h1><div id="cs"></div><div class="obj" id="obj"></div><div id="rows"><p class="empty">Esperant la partida…</p></div>
<script>
const T=new URLSearchParams(location.search).get("t");let st=null,got=0;
const fmt=s=>{s=Math.max(0,Math.round(s));return Math.floor(s/60)+":"+String(s%60).padStart(2,"0")};
async function poll(){try{const r=await fetch("/m/state?t="+T,{cache:"no-store"});st=await r.json();got=Date.now()}catch(e){}}
async function tap(row,kind){try{await fetch("/m/tap?t="+T+"&row="+row+"&kind="+kind,{method:"POST"});navigator.vibrate&&navigator.vibrate(40)}catch(e){}setTimeout(poll,500)}
function draw(){const el=document.getElementById("rows");if(!st||!st.rows||!st.rows.length){el.innerHTML='<p class="empty">Esperant la partida…</p>';document.getElementById("obj").innerHTML="";document.getElementById("t").textContent="";return}
 const dt=(Date.now()-got)/1000;document.getElementById("t").textContent=st.time!=null?fmt(st.time+dt):"";
 document.getElementById("obj").innerHTML=(st.obj||[]).map(o=>"<div>"+o.name+" "+(o.left-dt>0?fmt(o.left-dt):"ja")+"</div>").join("");
 el.innerHTML=st.rows.map(r=>{return '<div class="row"><div class="n">'+r.name+'<small>'+(r.lane||"")+'</small></div>'+r.spells.map(s=>{const l=s.left-dt;return '<button class="'+(l>0?"run":"")+'" onclick="tap('+r.row+',\''+s.kind+'\')">'+(l>0?fmt(l):"llest")+"<span>"+s.spell+"</span></button>"}).join("")+"</div>"}).join("")}
poll();setInterval(poll,1000);setInterval(draw,250);
// ---- champion select from the phone: accept, ban, pick, spells and runes ----
const SP={4:"Flash",14:"Ignite",12:"Teleport",7:"Heal",3:"Exhaust",21:"Barrier",6:"Ghost",1:"Cleanse",11:"Smite"};
let cs=null,csList={},csSel=0,csType="",csMsg="",csTyping=false;
const ic=k=>k>0?'<img src="/m/icon?t='+T+'&k='+k+'" alt="">':'<i></i>';
const esc=s=>String(s==null?"":s).replace(/[&<>"]/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;"}[c]));
async function csPoll(){
  try{const want=cs&&(cs.turn||cs.next)?(cs.turn||cs.next).type:"";const need=want&&!csList[want]?"&list="+want:"";
    const r=await fetch("/m/cs?t="+T+need,{cache:"no-store"});const d=await r.json();if(d.list&&want)csList[want]=d.list;
    if(d.phase!=="ChampSelect"){csList={};csSel=0}cs=d}catch(e){cs=null}
  csDraw()}
async function csDo(q){try{const r=await fetch("/m/cs/do?t="+T+"&"+q,{method:"POST"});const d=await r.json();
  csMsg=d.ok?"Fet.":(d.why==="no_data"?"No tinc partides de Challengers d'aquest campió.":"No s'ha pogut: "+(d.why||"?"));
  if(d.runes===false&&d.runes_why==="full")csMsg="El client no té cap pàgina de runes lliure: esborra'n una.";
  navigator.vibrate&&navigator.vibrate(40)}catch(e){csMsg="L'ordinador no respon."}setTimeout(csPoll,300)}
function csPick(k){csSel=k;csDo("a=hover&champ="+k)}
function csDraw(){
  const el=document.getElementById("cs");if(!cs||!cs.client){el.innerHTML="";return}
  if(cs.phase==="ReadyCheck"){el.innerHTML='<div class="cs"><h2>Partida trobada!</h2><div class="big"><button class="acc" onclick="csDo(\'a=accept\')">Acceptar</button><button class="dec" onclick="csDo(\'a=decline\')">Rebutjar</button></div></div>';return}
  if(cs.phase!=="ChampSelect"){el.innerHTML="";return}
  if(csTyping)return; // don't redraw under the finger while searching
  const a=cs.turn||cs.next,me=cs.me||{},mine=a&&cs.turn;const tp=a?(a.type==="ban"?"banejar":"triar"):"";
  let h='<div class="cs"><h2><span>'+(mine?"Et toca "+tp:a?"Després et toca "+tp:me.k&&!me.hover?"Campió triat":"Selecció de campions")+'</span><small>'+(cs.left>0?cs.left+" s":"")+'</small></h2>';
  h+='<div class="tm"><b>Equip</b>'+(cs.team||[]).map(p=>'<span>'+(p.k>0?'<img class="'+(p.hover?"h ":"")+(p.me?"me":"")+'" src="/m/icon?t='+T+'&k='+p.k+'">':'<i></i>')+'</span>').join("")+'</div>';
  h+='<div class="tm"><b>Rivals</b>'+(cs.enemy||[]).map(p=>ic(p.k)).join("")+'</div>';
  if((cs.bans||[]).length)h+='<div class="tm"><b>Bans</b>'+cs.bans.map(k=>'<span class="x">'+ic(k)+'</span>').join("")+'</div>';
  if(a){const list=csList[a.type]||[];if(csType!==a.type){csType=a.type;csSel=a.champ||0}
    h+='<input id="q" placeholder="Busca un campió" oninput="csFilter()" onfocus="csTyping=true" onblur="setTimeout(()=>{csTyping=false},300)">';
    h+='<div class="gr" id="gr">'+(list.length?list.map(c=>'<button data-n="'+esc(c.n.toLowerCase())+'" class="'+(c.k===csSel?"sel":"")+'" onclick="csPick('+c.k+')"><img loading="lazy" src="/m/icon?t='+T+'&k='+c.k+'">'+esc(c.n)+'</button>').join(""):'<p class="msg">Carregant els campions…</p>')+'</div>';
    const nm=(list.find(c=>c.k===csSel)||{}).n;
    h+='<button class="lock" '+(mine&&csSel?"":"disabled")+' onclick="csDo(\'a=lock&champ='+csSel+'\')">'+(mine?(a.type==="ban"?"Banejar ":"Bloquejar ")+(nm?esc(nm):""):"Encara no és el teu torn")+'</button>'}
  if(me.k>0&&!me.hover){
    const opt=v=>Object.entries(SP).map(([k,n])=>'<option value="'+k+'"'+(+k===v?" selected":"")+'>'+n+'</option>').join("");
    h+='<h2 style="margin-top:12px"><span>Encanteris</span></h2><div class="sp"><select id="s1" onchange="csSp()">'+opt(me.s1)+'</select><select id="s2" onchange="csSp()">'+opt(me.s2)+'</select></div>';
    h+='<h2 style="margin-top:12px"><span>Runes</span></h2><button class="lock" style="background:#2c3f6b;color:#fff" onclick="csDo(\'a=challenger&champ='+me.k+'\')">Runes dels Challengers</button>';
    h+='<div class="pg" style="margin-top:8px">'+(cs.pages||[]).map(p=>'<button class="'+(p.cur?"cur":"")+'" onclick="csDo(\'a=page&id='+p.id+'\')">'+esc(p.name)+'</button>').join("")+'</div>'}
  if(csMsg)h+='<p class="msg">'+esc(csMsg)+'</p>';
  const og=document.getElementById("gr"),sy=og?og.scrollTop:0,qv=(document.getElementById("q")||{}).value||"";
  el.innerHTML=h+'</div>';
  const ng=document.getElementById("gr");if(ng)ng.scrollTop=sy;const nq=document.getElementById("q");if(nq&&qv){nq.value=qv;csFilter()}}
function csFilter(){const v=document.getElementById("q").value.toLowerCase();document.querySelectorAll("#gr button").forEach(b=>b.style.display=b.dataset.n.includes(v)?"":"none")}
function csSp(){csDo("a=spells&s1="+document.getElementById("s1").value+"&s2="+document.getElementById("s2").value)}
csPoll();setInterval(csPoll,1500);

</script></body></html>`
