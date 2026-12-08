// RiftMate on the phone, beyond the champion select: rank, games and reports, guides, lore, Best plays, friends and
// study. The computer answers through the relay ({"a":"get"} → a "data" message, or a file when it's big); what
// came last time shows at once (kept on the phone) and is refreshed in the background.

// ---------- plumbing ----------
const fetchCb = {};
let fetchN = 0;
window.rmFetched = (id, ok, text) => { const f = fetchCb[id]; if (!f) return; delete fetchCb[id]; ok ? f.res(text) : f.rej(new Error("fetch")); };
// a GET without the browser's cross-site rules (the app does it); in a browser (tests), a normal fetch
function getText(url){
  if (window.RM?.fetch) return new Promise((res, rej) => { const id = "f" + (++fetchN); fetchCb[id] = {res, rej}; RM.fetch(url, id); setTimeout(() => { if (fetchCb[id]) { delete fetchCb[id]; rej(new Error("timeout")); } }, 40000); });
  return fetch(url).then(r => { if (!r.ok) throw new Error(r.status); return r.text(); });
}
const getJSON = url => getText(url).then(t => JSON.parse(t));

const pending = {};
let reqN = 0;
// the PC said it got the question
window.onAck = d => { const p = pending[d.id]; if (p) { p.acked = true; p.pcv = d.v; } };
// gzip'd base64 -> object
async function unz(b64){
  const bin = Uint8Array.from(atob(b64), c => c.charCodeAt(0));
  const txt = await new Response(new Blob([bin]).stream().pipeThrough(new DecompressionStream("gzip"))).text();
  return JSON.parse(txt);
}
// the answer of the computer to "get": in pieces (new PCs) or whole / as a file (older ones)
window.onData = async (d, att) => {
  const p = pending[d.id]; if (!p) return;
  p.acked = true;
  let data;
  if (d.z) {
    p.parts = p.parts || []; p.parts[d.i] = d.c;
    if (p.parts.filter(x => x != null).length < d.n) return;
    try { data = await unz(p.parts.join("")); } catch (e) { delete pending[d.id]; clearTimeout(p.timer); noPC = NO_READ; return p.rej(e); }
  } else {
    data = d.d;
    if (data === undefined && att?.url) { try { data = await getJSON(att.url); } catch (e) { delete pending[d.id]; clearTimeout(p.timer); noPC = NO_FILE; return p.rej(new Error("file")); } }
  }
  delete pending[d.id]; clearTimeout(p.timer); saveKeys(data); p.res(data);
};
// ask the computer; what it said last time is kept (cache key w|q)
function askPC(w, q = ""){
  return new Promise((res, rej) => {
    if (!topic) { noPC = NO_PAIR; return rej(new Error("unpaired")); }
    const id = Date.now().toString(36) + (++reqN);
    pending[id] = {res: v => { try { localStorage.setItem("c:" + w + "|" + q, JSON.stringify(v)); } catch (e) {} res(v); }, rej,
      timer: setTimeout(() => { const p = pending[id]; delete pending[id]; noPC = NO_ACK; rej(new Error("timeout")); }, w === "guide" ? 75000 : 45000)};
    send({a: "get", w, q, id});
  });
}
// ---------- Without the computer: the app asks Riot and Gemini itself ----------
// The PC sends its keys (end-to-end encrypted) with your rank and games; when the PC doesn't answer, the screens
// that can come from Riot directly (rank, games, a game's scoreboard, guides) do. The LP of each game and the
// reports still need the PC: what it sent last is shown.
function saveKeys(d){ try { if (d?.keys?.riot || d?.keys?.ai) localStorage.setItem("keys", JSON.stringify(d.keys)); } catch (e) {} }
const KEYS = () => { try { return JSON.parse(localStorage.getItem("keys") || "null"); } catch (e) { return null; } };
let pcOffAt = 0; // when the PC last didn't answer (then the app goes straight to Riot, without waiting)
const pcOff = () => Date.now() - pcOffAt < 180000;
function ask(w, q = ""){
  const k = KEYS(), dir = DIRECT[w];
  if (!dir || !(k?.riot || (w === "guide" && k?.ai))) return askPC(w, q);
  return new Promise((res, rej) => {
    let done = false, directFailed = false, pcFailed = false;
    const fin = v => { if (!done) { done = true; res(v); } };
    const pc = askPC(w, q);
    pc.then(v => { pcOffAt = 0; fin(v); }, e => { pcFailed = true; if (directFailed && !done) rej(e); });
    setTimeout(() => {
      if (done) return;
      dir(q).then(v => { pcOffAt = Date.now(); try { localStorage.setItem("c:" + w + "|" + q, JSON.stringify(v)); } catch (e) {} fin(v); },
        e => { directFailed = true; if (pcFailed && !done) { noPC = NO_DIRECT(e); rej(e); } });
    }, pcOff() ? 0 : 5000);
  });
}
const NO_DIRECT = e => `<p class="warn">Ni l'ordinador respon ni he pogut demanar-ho a Riot directament (${esc(e?.message || "error")}). Si la clau de Riot és de desenvolupament, caduca cada 24 h: renova-la al PC.</p>`;
const memo = (k, v) => { try { if (v !== undefined) { localStorage.setItem(k, JSON.stringify(v)); return v; } return JSON.parse(localStorage.getItem(k) || "null"); } catch (e) { return null; } };
function riot(host, path){
  const k = KEYS(); if (!k?.riot) return Promise.reject(new Error("sense clau de Riot"));
  return getJSON(`https://${host}.api.riotgames.com${path}${path.includes("?") ? "&" : "?"}api_key=${encodeURIComponent(k.riot)}`).catch(() => { throw new Error("Riot no respon o la clau ha caducat"); });
}
async function myPuuid(){
  const k = KEYS(); if (k.puuid) return k.puuid;
  const c = memo("puuid:" + k.riot_id); if (c) return c;
  const [n, t] = String(k.riot_id || "").split("#"); if (!n || !t) throw new Error("no sé el teu Riot ID");
  const a = await riot(k.region || "europe", `/riot/account/v1/accounts/by-riot-id/${encodeURIComponent(n)}/${encodeURIComponent(t)}`);
  return memo("puuid:" + k.riot_id, a.puuid);
}
async function dRank(){
  const k = KEYS(), list = await riot(k.plat || "euw1", `/lol/league/v4/entries/by-puuid/${await myPuuid()}`);
  const queues = ["RANKED_SOLO_5x5", "RANKED_FLEX_SR"].map(q => list.find(e => e.queueType === q)).filter(Boolean).map(e => {
    const g = e.wins + e.losses; return {queue: e.queueType, tier: e.tier, rank: e.rank, lp: e.leaguePoints, wins: e.wins, losses: e.losses, wr: g ? Math.round(100 * e.wins / g) : 0}; });
  return {riot_id: k.riot_id, queues};
}
async function dHome(){
  const c = cached("home") || {games: [], lp: []};
  return {...c, rank: await dRank(), today: new Date().toISOString().slice(0, 10), direct: true};
}
const QUEUE_TXT = {420: "Solo/Duo", 440: "Flexible", 400: "Normal", 430: "Normal", 490: "Ràpida", 450: "ARAM", 1700: "Arena", 1900: "URF", 900: "URF", 0: "Personalitzada"};
const SPELL_ID = {4: "Flash", 14: "Ignite", 7: "Heal", 12: "Teleport", 3: "Exhaust", 21: "Barrier", 6: "Ghost", 1: "Cleanse", 11: "Smite"};
// the scoreboard and the app's score, as the PC makes them (board.go)
function makeBoard(m, puuid, ranks){
  idx(); const inf = m.info, mins = Math.max(1, inf.gameDuration / 60), teamIdx = {};
  const champId = key => { const c = champs[String(key)]; return c ? c.id : ""; };
  const teams = inf.teams.map((t, i) => { teamIdx[t.teamId] = i; const o = t.objectives || {};
    return {id: t.teamId, win: t.win, k: 0, d: 0, a: 0, gold: 0, dmg: 0, towers: o.tower?.kills || 0, inhibs: o.inhibitor?.kills || 0, dragons: o.dragon?.kills || 0,
      barons: o.baron?.kills || 0, heralds: o.riftHerald?.kills || 0, grubs: o.horde?.kills || 0, atakhan: o.atakhan?.kills || 0, bans: (t.bans || []).filter(b => b.championId > 0).map(b => champId(b.championId)).filter(Boolean)}; });
  const players = inf.participants.map(p => {
    const t = teams[teamIdx[p.teamId]]; if (t) { t.k += p.kills; t.d += p.deaths; t.a += p.assists; t.gold += p.goldEarned; t.dmg += p.totalDamageDealtToChampions; }
    const r = ranks?.[p.puuid];
    return {name: p.riotIdGameName || p.summonerName, tag: p.riotIdTagline, champ: p.championName, level: p.champLevel, spells: [SPELL_ID[p.summoner1Id] || "", SPELL_ID[p.summoner2Id] || ""],
      keystone: p.perks?.styles?.[0]?.selections?.[0]?.perk || 0, sub: p.perks?.styles?.[1]?.style || 0,
      items: [p.item0, p.item1, p.item2, p.item3, p.item4, p.item5, p.item6], k: p.kills, d: p.deaths, a: p.assists, cs: p.totalMinionsKilled + p.neutralMinionsKilled,
      kp: p.challenges?.killParticipation || 0, dmg: p.totalDamageDealtToChampions, gold: p.goldEarned, vision: p.visionScore, team: p.teamId, pos: p.teamPosition,
      me: p.puuid === puuid, fb: p.firstBloodKill, multi: p.largestMultiKill, remake: p.gameEndedInEarlySurrender, tier: r?.tier, rank: r?.rank};
  });
  for (const p of players) {
    const kda = Math.min(10, (p.k + p.a) / Math.max(1, p.d)), share = p.dmg / Math.max(1, teams[teamIdx[p.team]]?.dmg || 1);
    let per = p.cs / mins / 10; if (String(p.pos).toUpperCase() === "UTILITY") per = p.vision / mins / 2.5;
    p.score = Math.round((kda * 0.35 + p.kp * 3 + share * 6 + Math.min(1.2, per) * 1.5 - p.d / mins * 2 + (teams[teamIdx[p.team]]?.win ? 0.5 : 0)) * 100) / 100;
  }
  let mvp = false, ace = false;
  players.map((p, i) => i).sort((a, b) => players[b].score - players[a].score).forEach((i, place) => {
    const p = players[i], win = teams[teamIdx[p.team]]?.win; p.place = place + 1;
    if (win && !mvp) { p.badge = "MVP"; mvp = true; } else if (!win && !ace) { p.badge = "ACE"; ace = true; }
  });
  return {minutes: mins, teams, players};
}
// a game, read once and kept (a finished game never changes); only the last ones are kept
async function matchOf(id){
  let m = memo("mt:" + id); if (m) return m;
  const k = KEYS(); m = await riot(k.region || "europe", `/lol/match/v5/matches/${id}`);
  const slim = {info: {gameDuration: m.info.gameDuration, gameEndTimestamp: m.info.gameEndTimestamp, queueId: m.info.queueId, teams: m.info.teams, participants: m.info.participants.map(p => {
    const {challenges, perks, ...rest} = p; return {...Object.fromEntries(Object.entries(rest).filter(([x, v]) => typeof v !== "object")), challenges: {killParticipation: challenges?.killParticipation}, perks: {styles: (perks?.styles || []).map(s => ({style: s.style, selections: (s.selections || []).slice(0, 1).map(x => ({perk: x.perk}))}))}}; })}};
  const keep = memo("mt:index") || []; keep.unshift(id); for (const old of keep.splice(80)) localStorage.removeItem("mt:" + old); memo("mt:index", keep);
  try { memo("mt:" + id, slim); } catch (e) {}
  return slim;
}
async function dMatches(q){
  const k = KEYS(), puuid = await myPuuid(), start = +q || 0;
  const ids = await riot(k.region || "europe", `/lol/match/v5/matches/by-puuid/${puuid}/ids?start=${start}&count=10`);
  const ms = await Promise.all(ids.map(async id => { try { const m = await matchOf(id); return {id, queue: m.info.queueId, queue_txt: QUEUE_TXT[m.info.queueId] || "Partida", end: Math.round(m.info.gameEndTimestamp / 1000), duration: m.info.gameDuration, board: makeBoard(m, puuid)}; } catch (e) { return null; } }));
  const c = cached("matches", "0") || {};
  const out = {m: {matches: ms.filter(Boolean)}, lp: c.lp || {}, rep: c.rep || {}, ver: c.ver || ddv, direct: true};
  if (!start) { out.series = c.series || []; try { out.rank = await dRank(); } catch (e) { out.rank = c.rank; } }
  return out;
}
async function dBoard(id){
  const k = KEYS(), puuid = await myPuuid(), m = await matchOf(id), ranks = {};
  await Promise.all(m.info.participants.map(async p => { try { const l = await riot(k.plat || "euw1", `/lol/league/v4/entries/by-puuid/${p.puuid}`); const e = l.find(x => x.queueType === "RANKED_SOLO_5x5"); if (e) ranks[p.puuid] = e; } catch (e) {} }));
  return {board: makeBoard(m, puuid, ranks)};
}
// a champion's guide made by the AI on the phone (the same instructions as the PC's)
async function dGuide(id){
  const c = cached("guide", id); if (c?.ai && !c.ai.error) return c;
  const k = KEYS(); if (!k?.ai) throw new Error("sense clau de Gemini");
  const d = await getJSON(`https://ddragon.leagueoflegends.com/cdn/${ddv || ver}/data/es_ES/champion/${id}.json`), ch = Object.values(d.data)[0];
  const strip = t => String(t || "").replace(/<[^>]+>/g, "");
  const kit = `${ch.name}. Pasiva ${ch.passive.name}: ${strip(ch.passive.description)}\n` + ch.spells.slice(0, 4).map((s, i) => `${"QWER"[i]} ${s.name} (CD ${s.cooldownBurn}, alcance ${s.rangeBurn}): ${strip(s.tooltip).slice(0, 400)}`).join("\n");
  const sys = `Ets un entrenador de League of Legends de nivell Challenger. Escrius en català, curt i concret, per a un jugador de Platí que vol aprendre un campió.
Fes servir NOMÉS les habilitats que et passo (són les del pedaç actual): no t'inventis efectes.
Respon un JSON: {"role": una frase (posició habitual i estil), "tips": 4 o 5 frases (com fer servir cada habilitat i l'error típic), "spikes": una frase (quan és fort), "combos": 3 o 4 combos de més fàcil a més difícil, cadascun {"n": nom curt, "l": 1 fàcil|2 mitjà|3 difícil, "s": les tecles en ordre, "how": una frase}, "practice": una frase de què practicar a l'eina de pràctica}.
A "s" només pots fer servir: "Q","W","E","R" (habilitats), "Q2","Q3","E2","R2" (segona o tercera activació), "AA" (cop bàsic), "F" (Flash). Només combos que el kit permet de veritat i que els jugadors fan servir.`;
  const g = await gemini(sys, `Campió: ${ch.name} (pedaç ${ddv || ver})\nHabilitats:\n${kit}`);
  const old = cached("guide", id) || {};
  return {...old, ai: g, direct: true};
}
async function gemini(sys, user){
  const k = KEYS(), models = [k.model, "gemini-2.5-flash", "gemini-flash-latest"].filter((x, i, a) => x && a.indexOf(x) === i);
  let last;
  for (const model of models) {
    try {
      const r = await fetch(`https://generativelanguage.googleapis.com/v1beta/models/${model}:generateContent?key=${encodeURIComponent(k.ai)}`, {method: "POST", headers: {"Content-Type": "application/json"},
        body: JSON.stringify({systemInstruction: {parts: [{text: sys}]}, contents: [{role: "user", parts: [{text: user}]}], generationConfig: {maxOutputTokens: 8192, temperature: 0.4, responseMimeType: "application/json"}})});
      if (!r.ok) { last = new Error("la IA ha dit " + r.status); continue; }
      const j = await r.json(), txt = (j.candidates?.[0]?.content?.parts || []).map(p => p.text || "").join("");
      return JSON.parse(txt.replace(/^```json|```$/g, "").trim());
    } catch (e) { last = e; }
  }
  throw last || new Error("la IA no respon");
}
const DIRECT = {home: dHome, matches: dMatches, board: dBoard, guide: dGuide};
const cached = (w, q = "") => { try { return JSON.parse(localStorage.getItem("c:" + w + "|" + q) || "null"); } catch (e) { return null; } };
// why it didn't work, as precisely as the app can tell
const NO_ACK = `<p class="warn">L'ordinador no ha respost. O RiftMate no està obert al PC, o el relé gratuït (ntfy.sh) ja no accepta més missatges del PC avui (en deixa 250 al dia): llavors torna a funcionar quan es renova el límit.</p>`;
const NO_LOST_UNUSED = `<p class="warn">L'ordinador ha rebut la petició, però la resposta no ha arribat. Torna-ho a provar; si continua, envia el registre del PC.</p>`;
const NO_FILE = `<p class="warn">L'ordinador ha respost, però no he pogut baixar la resposta. Actualitza RiftMate al PC (3.2.6 o més nou).</p>`;
const NO_READ = `<p class="warn">La resposta de l'ordinador ha arribat malmesa. Torna-ho a provar.</p>`;
const NO_PAIR = `<p class="warn">El mòbil no està vinculat amb l'ordinador: escaneja el codi QR d'Ajustos al PC.</p>`;
let noPC = NO_ACK;
// show what's kept, then ask and show the new one
async function showData(el, w, q, render){
  const c = cached(w, q);
  if (c) el.innerHTML = render(c); else el.innerHTML = `<p class="muted">Carregant…</p>`;
  try { const d = await ask(w, q); el.innerHTML = render(d); }
  catch (e) { if (!c) el.innerHTML = noPC; else el.insertAdjacentHTML("afterbegin", `<p class="muted">Sense connexió amb l'ordinador: és el que hi havia l'última vegada.</p>`); }
}

const keyOfId = {};
function idx(){ if (Object.keys(keyOfId).length) return; for (const [k, c] of Object.entries(champs)) keyOfId[c.id.toLowerCase()] = k; }
const picId = id => { idx(); const k = keyOfId[String(id || "").toLowerCase()]; return k ? pic(k) : ""; };
const imgId = (id, cls = "") => { const u = picId(id); return u ? `<img class="${cls}" src="${u}" alt="">` : `<i></i>`; };
const nameId = id => { idx(); const k = keyOfId[String(id || "").toLowerCase()]; return k ? cName(k) : id; };
const mm = s => { s = Math.round(s || 0); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`; };
const today = () => new Date().toISOString().slice(0, 10);

// ---------- tabs and pages ----------
let tab = localStorage.getItem("tab") || "Partida";
function showTab(t){
  tab = t; try { localStorage.setItem("tab", t); } catch (e) {}
  document.querySelectorAll(".tab").forEach(s => s.hidden = s.id !== "t" + t);
  document.querySelectorAll("#nav button").forEach(b => b.classList.toggle("on", b.dataset.t === t));
  closePage();
  ({Rang: drawRang, Partides: drawPartides, Guies: drawGuies, Mes: drawMes})[t]?.();
  window.scrollTo(0, 0);
}
$("#nav").addEventListener("click", e => { const b = e.target.closest("button[data-t]"); if (b) showTab(b.dataset.t); });
const pageStack = [];
function openPage(title, html){
  pageStack.push({title, html: $("#pBody").innerHTML, prevTitle: $("#pTitle").textContent, open: !$("#page").hidden});
  $("#pTitle").textContent = title; $("#pBody").innerHTML = html; $("#page").hidden = false; $("#page").scrollTop = 0;
  history.pushState({p: pageStack.length}, "");
  return $("#pBody");
}
function closePage(){ pageStack.length = 0; $("#page").hidden = true; $("#pBody").innerHTML = ""; }
function backPage(){
  const prev = pageStack.pop();
  if (!prev || !prev.open) { $("#page").hidden = true; $("#pBody").innerHTML = ""; return; }
  $("#pTitle").textContent = prev.prevTitle; $("#pBody").innerHTML = prev.html;
}
$("#pBack").addEventListener("click", () => history.back());
window.addEventListener("popstate", () => { if (!$("#page").hidden) backPage(); });
// a game found or a champion select: to the Partida tab; elsewhere, a banner to go there
let lastPhase = "";
setInterval(() => {
  const ph = cs?.phase || "";
  if (ph !== lastPhase && (ph === "ReadyCheck" || ph === "ChampSelect") && tab !== "Partida") showTab("Partida");
  lastPhase = ph;
  $("#csBanner").innerHTML = (ph === "ChampSelect" || ph === "ReadyCheck") && tab !== "Partida" ? `<div class="card" style="border-color:var(--orange)" onclick="showTab('Partida')"><b>${ph === "ReadyCheck" ? "Partida trobada!" : "Selecció de campions en curs"}</b> <span class="muted">Toca per anar-hi</span></div>` : "";
}, 700);

// ---------- Rank ----------
const TIERS = ["IRON", "BRONZE", "SILVER", "GOLD", "PLATINUM", "EMERALD", "DIAMOND", "MASTER", "GRANDMASTER", "CHALLENGER"];
const TIER_CA = {IRON: "Ferro", BRONZE: "Bronze", SILVER: "Plata", GOLD: "Or", PLATINUM: "Platí", EMERALD: "Esmeralda", DIAMOND: "Diamant", MASTER: "Mestre", GRANDMASTER: "Gran Mestre", CHALLENGER: "Challenger"};
const DIV = {I: 1, II: 2, III: 3, IV: 4};
const rankAbs = q => { const t = TIERS.indexOf(q.tier); if (t < 0) return null; return t >= 7 ? 2800 + q.lp : t * 400 + (4 - (DIV[q.rank] || 4)) * 100 + q.lp; };
const absTxt = a => { if (a >= 2800) return `Mestre+ · ${Math.round(a - 2800)} LP`; const t = Math.floor(a / 400), d = 4 - Math.floor((a % 400) / 100); return `${TIER_CA[TIERS[t]]} ${d} · ${Math.round(a % 100)} LP`; };
function drawRang(){
  showData($("#tRang"), "home", "", d => {
    const qs = d.rank?.queues || [], solo = qs.find(q => q.queue === "RANKED_SOLO_5x5");
    let h = d.direct ? `<p class="muted" style="font-size:.78rem">🔌 L'ordinador no respon: el rang és directe de Riot; la resta, el que va enviar l'últim cop.</p>` : "";
    if (d.rank?.error) h += `<div class="card"><p class="warn">${d.rank.error === "no_key" ? "A l'ordinador falta la clau de Riot." : esc(d.rank.error)}</p></div>`;
    for (const q of qs) h += `<div class="card">${emblem(q.tier, "embr")}<p class="muted">${q.queue === "RANKED_SOLO_5x5" ? "Solo/Duo" : "Flex"}</p><div class="big2 tier">${TIER_CA[q.tier] || q.tier} ${TIERS.indexOf(q.tier) >= 7 ? "" : (DIV[q.rank] || "")} · ${q.lp} LP</div><p>${q.wins}V – ${q.losses}D · ${q.wr}%</p></div>`;
    // today and the LP of your last Solo/Duo games (the account you play with)
    const lp = (d.lp || []).filter(x => typeof x.d === "number" && (!d.rank?.riot_id || !x.acct || x.acct === d.rank.riot_id));
    const td = lp.filter(x => String(x.date).startsWith(d.today || today()));
    if (td.length) { const w = td.filter(x => x.d > 0).length, sum = td.reduce((a, x) => a + x.d, 0);
      h += `<div class="card"><p class="muted">Avui</p><div class="big2">${w}V – ${td.length - w}D <span style="color:${sum >= 0 ? "#36d1c4" : "#ff5b45"}">${sum >= 0 ? "+" : ""}${sum} LP</span></div></div>`; }
    if (lp.length >= 3) {
      const ser = lp.slice(0, 40).reverse(); let acc = 0; const pts = [0, ...ser.map(x => acc += x.d)];
      const mn = Math.min(...pts), mx = Math.max(...pts), W = 320, H = 120, sx = W / (pts.length - 1), sy = v => H - 8 - (v - mn) / Math.max(1, mx - mn) * (H - 16);
      h += `<div class="card"><p class="muted">LP de les últimes ${ser.length} partides de Solo/Duo</p><svg viewBox="0 0 ${W} ${H}" style="width:100%;height:auto"><polyline fill="none" stroke="#d6aa5a" stroke-width="2.5" points="${pts.map((v, i) => `${(i * sx).toFixed(1)},${sy(v).toFixed(1)}`).join(" ")}"/></svg><p class="muted">${acc >= 0 ? "+" : ""}${acc} LP en total</p></div>`;
      // the MMR from the LP: what Riot gives and takes comes from it (same rule as the computer's MMR tab)
      if (solo) { const last = lp.slice(0, 20), W1 = last.filter(x => x.d > 0), L1 = last.filter(x => x.d < 0);
        if (W1.length && L1.length) { const aw = W1.reduce((a, x) => a + x.d, 0) / W1.length, al = -L1.reduce((a, x) => a + x.d, 0) / L1.length, off = Math.max(-300, Math.min(300, (aw - al) * 12)), est = rankAbs(solo) + off;
          h += `<div class="card"><p class="muted">MMR estimat</p><div class="big2">~${absTxt(est)}</div><p>${off >= 0 ? "Uns " + Math.round(off) + " per sobre del teu rang: guanyes més LP dels que perds." : "Uns " + Math.round(-off) + " per sota del teu rang: guanyes menys LP dels que perds."}</p><p class="muted">Guanyes +${aw.toFixed(1)} i perds −${al.toFixed(1)} de mitjana.</p></div>`; } }
    }
    if ((d.games || []).length) h += `<p class="muted">Últimes partides</p>` + d.games.slice(0, 5).map(gameRow).join("");
    return h || `<div class="card"><p class="muted">Encara no hi ha dades.</p></div>`;
  });
}

// ---------- Games and reports ----------
function gameRow(g){
  const win = g.result === "Victòria", lose = g.result === "Derrota", lp = g.lp?.delta, k = g.kda || [0, 0, 0];
  return `<div class="li ${win ? "win" : lose ? "lose" : ""}" onclick="openReport('${esc(g.date)}')">${imgId(g.id)}<div class="x"><b><span class="rs">${esc(g.result || "—")}</span>${typeof lp === "number" ? ` <small>${lp >= 0 ? "+" : ""}${lp} LP</small>` : ""}</b><small>${esc(g.champion)}${g.opponent ? " contra " + esc(g.opponent) : ""} · ${esc(String(g.date).slice(5, 16))}</small></div>
    <div class="r"><b>${k.join("/")}</b><small>${g.csm != null ? (+g.csm).toFixed(1) + " CS/min" : ""}</small></div></div>`;
}
// ---------- Games: the history as on the PC (rank, LP chart, a card per game, its scoreboard when opened) ----------
const SPELL_DD = {Flash: "SummonerFlash", Ignite: "SummonerDot", Heal: "SummonerHeal", Teleport: "SummonerTeleport", Exhaust: "SummonerExhaust",
  Barrier: "SummonerBarrier", Ghost: "SummonerHaste", Cleanse: "SummonerBoost", Smite: "SummonerSmite"};
let ddv = localStorage.getItem("ddv") || "";
const ddImg = (kind, file) => `https://ddragon.leagueoflegends.com/cdn/${ddv || ver}/img/${kind}/${file}.png`;
const champPic = id => { idx(); const k = keyOfId[String(id || "").toLowerCase()]; return k ? pic(k) : ddImg("champion", id); };
const emblemUrl = t => `https://raw.communitydragon.org/latest/plugins/rcp-fe-lol-static-assets/global/default/images/ranked-emblem/emblem-${String(t || "").toLowerCase()}.png`;
const emblem = (t, cls) => t ? `<span class="${cls || "embx"}"><img src="${emblemUrl(t)}" alt="" onerror="this.parentNode.remove()"></span>` : "";
const fmt1 = x => (Math.round(x * 10) / 10).toFixed(1).replace(".", ",");
const kGold = v => v >= 1000 ? (v / 1000).toFixed(1).replace(".", ",") + "k" : String(v);
// runes: Riot's own icons (Data Dragon), read once
let RUNES = null;
async function loadRunes(){
  if (RUNES || !ddv) return;
  try { const list = await getJSON(`https://ddragon.leagueoflegends.com/cdn/${ddv}/data/es_ES/runesReforged.json`); RUNES = {};
    for (const st of list) { RUNES[st.id] = st.icon; for (const sl of st.slots || []) for (const r of sl.runes || []) RUNES[r.id] = r.icon; }
    fillRunes(); } catch (e) {}
}
function fillRunes(){ if (!RUNES) return; document.querySelectorAll("img.rn[data-rune]").forEach(i => { const ic = RUNES[i.dataset.rune]; if (ic) { i.src = "https://ddragon.leagueoflegends.com/cdn/img/" + ic; i.removeAttribute("data-rune"); } }); }
const runeImg = id => id ? `<img class="rn" data-rune="${id}" alt="">` : "";
const spellImg = x => SPELL_DD[x] ? `<img src="${ddImg("spell", SPELL_DD[x])}" alt="">` : `<img alt="">`;
const ago = t => { const m = Math.round((Date.now() / 1000 - t) / 60); return m < 60 ? `fa ${m} min` : m < 1440 ? `fa ${Math.round(m / 60)} h` : `fa ${Math.round(m / 1440)} d`; };
const DIV_TXT = {I: 1, II: 2, III: 3, IV: 4};
const TIER_IDX = t => TIERS.indexOf(t);
const absOf = q => { const t = TIER_IDX(q.tier); return t < 0 ? null : t >= 7 ? 2800 + q.lp : t * 400 + (4 - (DIV_TXT[q.rank] || 4)) * 100 + q.lp; };
const absName = a => { if (a >= 2800) return {tier: "MASTER", rank: "", lp: a - 2800}; const t = Math.floor(a / 400); return {tier: TIERS[t], rank: ["IV", "III", "II", "I"][Math.floor((a % 400) / 100)], lp: a % 100}; };
const tierTxt = n => `${TIER_CA[n.tier] || n.tier}${TIER_IDX(n.tier) >= 7 ? "" : " " + (DIV_TXT[n.rank] || "")}`;

let mhList = [], mhLP = {}, mhRep = {}, mhNext = 0, mhTop = "", mhOpen = {};
function mhCard(m){
  const b = m.board, me = b?.players?.find(p => p.me); if (!me) return "";
  const team = (b.teams || []).find(t => t.id === me.team) || {}, win = team.win, rmk = me.remake;
  const mins = Math.max(1, m.duration / 60), kda = (me.k + me.a) / Math.max(1, me.d), lp = mhLP[m.id];
  const maxDmg = Math.max(...b.players.map(p => p.dmg || 0));
  const bd = [];
  if (me.badge === "MVP") bd.push(`<span class="top">MVP!</span>`); else if (me.badge === "ACE") bd.push(`<span class="vio">ACE</span>`); else if (me.place) bd.push(`<span class="pl">${["1r", "2n", "3r", "4t"][me.place - 1] || me.place + "è"}</span>`);
  if (me.fb) bd.push(`<span>First Blood</span>`);
  if (me.multi >= 3) bd.push(`<span>${{3: "Triple kill", 4: "Quadra kill"}[me.multi] || "Pentakill"}</span>`); else if (me.multi === 2) bd.push(`<span>Double kill</span>`);
  if (me.dmg === maxDmg && !rmk) bd.push(`<span>Més dany</span>`);
  if (me.cs / mins >= 8 && !rmk) bd.push(`<span>Bon farm</span>`);
  if (me.d === 0 && !rmk) bd.push(`<span>Sense morir</span>`);
  const it = (id, cls = "") => `<span class="${cls}">${id ? `<img src="${ddImg("item", id)}" alt="" onerror="this.remove()">` : ""}</span>`;
  const its = me.items || [], items = [0, 1, 2, 6].map(i => it(its[i], i === 6 ? "trk" : "")).join("") + [3, 4, 5].map(i => it(its[i])).join("");
  const side = id => b.players.filter(p => p.team === id).map(p => `<div class="${p.me ? "me" : ""}"><img src="${champPic(p.champ)}" alt="">${esc(p.name || "")}</div>`);
  const L = side(100), R = side(200), ppl = L.map((x, i) => x + (R[i] || "<div></div>")).join("");
  const kc = kda >= 5 ? "hi" : kda >= 3 ? "ok" : "";
  const dur = `${Math.floor(m.duration / 60)}:${String(m.duration % 60).padStart(2, "0")}`;
  return `<div class="mh ${rmk ? "" : win ? "win" : "lose"}${me.badge === "MVP" ? " mvp" : ""}" onclick="mhToggle('${esc(m.id)}')">
    <div class="chp"><img src="${champPic(me.champ)}" alt=""><span>${me.level}</span></div>
    <div class="mid">
      <div class="hd"><b>${rmk ? "Remake" : win ? "Victòria" : "Derrota"}</b>${typeof lp === "number" ? `<span class="lp ${lp >= 0 ? "up" : "dn"}">${lp >= 0 ? "+" : ""}${lp} LP</span>` : ""}<span>· ${esc(m.queue_txt || "")} · ${dur}${m.end ? " · " + ago(m.end) : ""}</span></div>
      <div class="row">
        <div class="st"><b class="kda ${kc}">${me.d ? fmt1(kda) : "Perfect"} KDA</b><small>${me.k} / ${me.d} / ${me.a}</small></div>
        <div class="st"><b>${fmt1(me.cs / mins)} CS/min</b><small>${me.cs} CS</small></div>
        <div class="st"><b>${Math.round(me.gold / mins)} or/min</b><small>${kGold(me.gold)} d'or</small></div>
      </div>
      <div class="row"><div class="sr">${(me.spells || []).map(spellImg).join("")}${runeImg(me.keystone)}${runeImg(me.sub)}</div><div class="itm">${items}</div></div>
      ${bd.length ? `<div class="bdg">${bd.join("")}</div>` : ""}
    </div>
    <div class="ppl">${ppl}</div></div>` + (mhOpen[m.id] ? `<div class="sbx" id="sb-${esc(m.id)}">${mhOpen[m.id] === "loading" ? `<p class="muted">Carregant la taula…</p>` : boardHTML(mhOpen[m.id])}</div>` : "");
}
// the scoreboard, as on the PC but in two lines per player (a phone is narrow)
function boardHTML(b){
  if (!b?.players) return `<p class="warn">No s'ha pogut llegir la taula.</p>`;
  const maxDmg = Math.max(1, ...b.players.map(p => p.dmg || 0)), place = n => ["1r", "2n", "3r", "4t"][n - 1] || `${n}è`;
  const myTeam = (b.players.find(p => p.me) || {}).team;
  const teams = b.teams.slice().sort((a, c) => (c.id === myTeam) - (a.id === myTeam));
  return `<h3>Taula de la partida</h3>` + teams.map(t => {
    const side = t.id === 100 ? "blue" : "red";
    const head = `<div class="sbh"><b class="${side}">${t.id === 100 ? "Equip blau" : "Equip vermell"}</b> · <b class="${t.win ? "ok" : "lossc"}">${t.win ? "Victòria" : "Derrota"}</b> · ${t.k} / ${t.d} / ${t.a}
      <small>🗼${t.towers ?? 0} · 🐉${t.dragons ?? 0} · 🟣${t.barons ?? 0} · ${kGold(t.gold || 0)} d'or · ${(t.dmg || 0).toLocaleString("ca-ES")} de dany</small>
      ${t.bans?.length ? `<div class="bans">${t.bans.map(id => `<img src="${champPic(id)}" alt="">`).join("")}</div>` : ""}</div>`;
    const rows = b.players.filter(p => p.team === t.id).map(p => {
      const kda = (p.k + p.a) / Math.max(1, p.d), its = p.items || [];
      return `<div class="sbr ${side}${p.me ? " me" : ""}">
        <div class="c1"><div class="chp2"><img src="${champPic(p.champ)}" alt=""><span>${p.level}</span></div>
          <div class="sp">${(p.spells || []).map(spellImg).join("")}${runeImg(p.keystone)}${runeImg(p.sub)}</div>
          <div class="nm"><b>${esc(p.name || "")}</b><span class="bb ${p.badge ? p.badge.toLowerCase() : ""}">${p.badge || place(p.place)}</span>${p.tier ? `<span class="tr">${emblem(p.tier, "embs")}${TIER_IDX(p.tier) >= 7 ? "" : (DIV_TXT[p.rank] || "")}</span>` : ""}</div>
          <div class="kd"><b>${p.k} / ${p.d} / ${p.a}</b><small class="${kda >= 4 ? "hi" : ""}">${kda.toFixed(2).replace(".", ",")} KDA</small></div></div>
        <div class="c2"><div class="its">${its.slice(0, 6).map(id => `<span>${id ? `<img src="${ddImg("item", id)}" alt="" onerror="this.remove()">` : ""}</span>`).join("")}<span class="tk">${its[6] ? `<img src="${ddImg("item", its[6])}" alt="">` : ""}</span></div>
          <small>${p.cs} CS · ${Math.round((p.kp || 0) * 100)}% KP</small>
          <div class="dm"><b>${(p.dmg || 0).toLocaleString("ca-ES")}</b><i><em style="width:${(100 * (p.dmg || 0) / maxDmg).toFixed(1)}%"></em></i></div></div></div>`;
    }).join("");
    return head + rows;
  }).join("") + `<p class="muted" style="font-size:.72rem">Dades oficials de Riot. El rang és el de Solo/Duo de cada jugador. La classificació (MVP, ACE, 1r…10è) és la puntuació de l'app, com al PC.</p>`;
}
async function mhToggle(id){
  if (mhOpen[id]) { delete mhOpen[id]; mhPaint(); return; }
  mhOpen[id] = "loading"; mhPaint();
  try { const h = await ask("board", id); mhOpen[id] = h?.board || {error: 1}; const m = mhList.find(x => x.id === id); if (m && h?.board) m.board = h.board; }
  catch (e) { mhOpen[id] = {}; }
  mhPaint();
}
// the rank, as at the top of the PC's history
function rankCard(rank){
  const q = (rank?.queues || []).find(x => x.queue === "RANKED_SOLO_5x5"); if (!q) return "";
  const a = absOf(q), next = a != null && a < 2800 ? Math.floor(a / 100) * 100 + 100 : null, nn = next != null ? absName(next) : null;
  return `<div class="card rk">${emblem(q.tier, "embl")}<div class="rkt"><b>${tierTxt(q)}</b><small>${q.lp} LP · Solo/Duo</small></div><div class="rkw"><b>${q.wins}V ${q.losses}D</b><small>Win rate ${q.wr}%</small></div>
    ${nn ? `<div class="rkn">${emblem(nn.tier, "embs")}<b>${tierTxt(nn)}</b> et falten ${next - a} LP</div>` : ""}</div>`;
}
// the LP of the last Solo/Duo games, as on the PC (the ridge: rising for wins, falling for losses, the line of the
// next division and the column of what's left), without the champions on it
function lpChart(d){
  const q = (d.rank?.queues || []).find(x => x.queue === "RANKED_SOLO_5x5"), a = q ? absOf(q) : null;
  const ser = (d.series || []).filter(x => typeof x.d === "number" && (!d.rank?.riot_id || !x.acct || x.acct === d.rank.riot_id));
  if (a == null || a >= 2800 || ser.length < 2) return "";
  const games = ser.slice().reverse(), pts = []; let cur = a;
  for (const g of ser) { pts.unshift({v: cur, g}); cur -= g.d; }
  pts.unshift({v: cur, g: null});
  const next = Math.floor(a / 100) * 100 + 100, W = 360, H = 190, L = 6, R = 70, T = 22, B = 22;
  const vs = pts.map(p => p.v).concat(next), lo = Math.min(...vs) - 10, hi = Math.max(...vs) + 6;
  const X = i => L + (W - L - R) * i / (pts.length - 1), Y = v => T + (H - T - B) * (hi - v) / Math.max(1, hi - lo), base = H - B;
  let g = `<defs><linearGradient id="gw" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#7fd8ff"/><stop offset="1" stop-color="#2f8fc9"/></linearGradient>
    <linearGradient id="gl" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ffd27a"/><stop offset="1" stop-color="#e0a93c"/></linearGradient>
    <linearGradient id="gp" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#ff9fd0" stop-opacity="0"/><stop offset=".5" stop-color="#ffb3dc" stop-opacity=".85"/><stop offset="1" stop-color="#ff9fd0" stop-opacity="0"/></linearGradient></defs>`;
  for (let i = 1; i < pts.length; i++) {
    const up = pts[i].v >= pts[i - 1].v, x0 = X(i - 1), x1 = X(i);
    g += `<polygon points="${x0},${base} ${x0},${Y(pts[i - 1].v)} ${x1},${Y(pts[i].v)} ${x1},${base}" fill="url(#${up ? "gw" : "gl"})"/>`;
  }
  // the pink glow where the result changes (a peak or a valley), as on the PC
  for (let i = 1; i < pts.length - 1; i++) if ((pts[i].v - pts[i - 1].v) * (pts[i + 1].v - pts[i].v) < 0)
    g += `<rect x="${X(i) - 6}" y="${Y(pts[i].v)}" width="12" height="${base - Y(pts[i].v)}" fill="url(#gp)"/>`;
  g += `<polyline fill="none" stroke="#fff" stroke-opacity=".55" stroke-width="1.5" points="${pts.map((p, i) => `${X(i).toFixed(1)},${Y(p.v).toFixed(1)}`).join(" ")}"/>`;
  g += `<line x1="${L}" x2="${W - R + 4}" y1="${Y(next)}" y2="${Y(next)}" stroke="#3fd07a" stroke-width="2"/>`;
  pts.forEach((p, i) => { if (!p.g) return; const up = p.g.d > 0;
    g += `<text x="${X(i)}" y="${Y(p.v) - 6}" text-anchor="middle" font-size="9" font-weight="700" fill="${up ? "#bfeaff" : "#ffe2a8"}">${up ? "+" : ""}${p.g.d}</text>`; });
  g += `<text x="${X(pts.length - 1)}" y="${Y(a) - 16}" text-anchor="middle" font-size="9" font-weight="800" fill="#fff">ARA</text>`;
  // the days under it
  let lastDay = "";
  pts.forEach((p, i) => { if (!p.g) return; const day = String(p.g.date).slice(0, 10); if (day === lastDay) return; lastDay = day;
    const dt = new Date(day + "T12:00"); g += `<text x="${X(i)}" y="${H - 6}" text-anchor="middle" font-size="9" fill="#8fa39c">${["dg", "dl", "dt", "dc", "dj", "dv", "ds"][dt.getDay()]} ${dt.getDate()}/${dt.getMonth() + 1}</text>`; });
  // the column: what's left to the next division
  const cx = W - R + 18, cw = 26, ch = H - T - B - 10, fill = ch * (a % 100) / 100;
  g += `<rect x="${cx}" y="${T}" width="${cw}" height="${ch}" rx="13" fill="#1f3a3a" stroke="#5fe0d0" stroke-opacity=".5"/>
    <rect x="${cx}" y="${T + ch - fill}" width="${cw}" height="${fill}" rx="13" fill="#4fd1d9"/>
    <text x="${cx + cw + 5}" y="${T + 14}" font-size="10" font-weight="800" fill="#ffd27a">+${next - a}</text>
    <text x="${cx + cw + 5}" y="${T + 26}" font-size="8" fill="#ffd27a">LP</text>`;
  const total = a - pts[0].v, w = ser.filter(x => x.d > 0).length;
  return `<div class="card lpc"><div class="lph"><b>Et falten ${next - a} LP per a ${tierTxt(absName(next))}</b><small>${ser.length} partides · ${w}V ${ser.length - w}D · <b class="${total >= 0 ? "ok" : "lossc"}">${total >= 0 ? "+" : ""}${total} LP</b></small></div>
    <svg viewBox="0 0 ${W} ${H}" width="100%">${g}</svg></div>`;
}
function mhPaint(){
  const el = $("#tPartides"); if (!el) return;
  el.innerHTML = mhTop + (mhList.map(mhCard).join("") || `<div class="card"><p class="muted">Encara no hi ha partides.</p></div>`) + (mhMoreOk ? `<button style="width:100%" onclick="mhMore(this)">Més partides</button>` : "");
  fillRunes();
}
let mhMoreOk = false;
function mhTake(d, add){
  if (d.error) return false;
  if (d.ver && d.ver !== ddv) { ddv = d.ver; localStorage.setItem("ddv", ddv); }
  loadRunes();
  Object.assign(mhLP, d.lp || {}); Object.assign(mhRep, d.rep || {});
  if (!add) { mhList = []; if (d.rank || d.series) mhTop = rankCard(d.rank) + lpChart(d); }
  const seen = new Set(mhList.map(m => m.id));
  for (const m of d.m?.matches || []) if (!seen.has(m.id)) mhList.push(m);
  mhMoreOk = (d.m?.matches || []).length >= 10;
  return true;
}
function drawPartides(){
  mhNext = 10;
  showData($("#tPartides"), "matches", "0", d => {
    if (d.error) return `<div class="card"><p class="warn">${d.error === "no_key" ? "A l'ordinador falta la clau de Riot." : esc(d.error)}</p></div>`;
    mhTake(d, false); setTimeout(fillRunes, 0);
    return (d.direct ? `<p class="muted" style="font-size:.78rem">🔌 L'ordinador no respon: dades directes de Riot. Els LP de cada partida i els informes arriben quan el PC torni a estar encès.</p>` : "") + mhTop + (mhList.map(mhCard).join("") || `<div class="card"><p class="muted">Encara no hi ha partides.</p></div>`) + (mhMoreOk ? `<button style="width:100%" onclick="mhMore(this)">Més partides</button>` : "");
  });
}
async function mhMore(btn){
  btn.disabled = true; btn.textContent = "Carregant…";
  try { const d = await ask("matches", String(mhNext)); mhNext += 10; mhTake(d, true); mhPaint(); }
  catch (e) { btn.disabled = false; btn.textContent = "Més partides"; }
}
async function openReport(date){
  const el = openPage("Informe", `<p class="muted">Carregant l'informe…</p>`);
  const render = r => {
    if (!r || r.error) return `<p class="warn">${esc(r?.error || "No s'ha pogut llegir.")}</p>`;
    const k = r.kda || [0, 0, 0], win = r.result === "Victòria";
    let h = `<div class="card"><div class="li ${win ? "win" : r.result === "Derrota" ? "lose" : ""}" style="margin:0">${imgId(champIdOf(r.champion))}<div class="x"><b class="rs">${esc(r.result || "")}</b><small>${esc(r.champion)} contra ${esc(r.opponent || "?")} · ${mm(r.duration)} · ${esc(r.date)}</small></div>${imgId(champIdOf(r.opponent))}</div>
      <div class="kv"><div><span>KDA</span><b>${k.join("/")}</b></div><div><span>CS/min</span><b>${r.cs_rate?.total ?? "—"}</b></div><div><span>Morts abans del 15</span><b>${r.deaths15 ?? "—"}</b></div></div></div>`;
    h += `<div class="card"><h2>Les teves notes</h2><textarea id="rNote" rows="3" style="width:100%;box-sizing:border-box">${esc(r.note || "")}</textarea><button class="btn" style="margin-top:8px" onclick="saveNote('${esc(r.date)}')">Desar la nota</button> <small class="muted" id="rNoteOk"></small></div>`;
    if (r.ai_review) h += `<div class="card"><h2>Lliçons de la IA</h2><p>${esc(r.ai_review)}</p></div>`;
    if (r.video?.summary) h += `<div class="card"><h2>Coach de vídeo</h2><p>${esc(r.video.summary)}</p></div>`;
    if ((r.tips || []).length) h += `<div class="card"><h2>Què millorar</h2><ul class="tips">${r.tips.map(t => `<li>${esc(typeof t === "string" ? t : t.text || "")}</li>`).join("")}</ul></div>`;
    if (r.cs && typeof r.cs === "object") { const ks = Object.keys(r.cs).filter(x => /^\d+$/.test(x)).sort((a, b) => a - b);
      if (ks.length) h += `<div class="card"><h2>Farm</h2><div class="kv">${ks.slice(0, 6).map(m => `<div><span>Minut ${m}</span><b>${r.cs[m]}</b></div>`).join("")}</div></div>`; }
    h += `<div class="card"><h2>Morts</h2>${(r.deaths || []).length ? r.deaths.map(d => `<p><b>${mm(d.t)}</b> · ${esc(d.kind || "")}${(d.by || []).length ? " · " + esc(d.by.join(", ")) : ""}</p>`).join("") : `<p class="muted">Cap mort.</p>`}</div>`;
    if ((r.objectives || []).length) h += `<div class="card"><h2>Objectius</h2><p class="muted">${r.objectives.map(o => `${mm(o.t)} ${esc(o.obj)} ${o.ours ? (o.me ? "✓" : "· sense tu") : "· rival"}`).join(" · ")}</p></div>`;
    return h;
  };
  const c = cached("report", date); if (c) el.innerHTML = render(c);
  try { const r = await ask("report", date); if (!$("#page").hidden) $("#pBody").innerHTML = render(r); } catch (e) { if (!c) $("#pBody").innerHTML = noPC; }
}
function saveNote(date){
  const text = $("#rNote").value; send({a: "note", date, text});
  try { const k = "c:report|" + date, c = JSON.parse(localStorage.getItem(k) || "null"); if (c) { c.note = text; localStorage.setItem(k, JSON.stringify(c)); } } catch (e) {}
  $("#rNoteOk").textContent = "Desada.";
}
function champIdOf(name){ idx(); const n = String(name || "").toLowerCase().replace(/[^a-z0-9]/g, ""); for (const [k, c] of Object.entries(champs)) if (c.id.toLowerCase() === n || c.n.toLowerCase().replace(/[^a-z0-9]/g, "") === n) return c.id; return ""; }

// ---------- Guides ----------
function drawGuies(){
  idx();
  const all = Object.values(champs).sort((a, b) => a.n.localeCompare(b.n));
  const allHtml = `<div class="card"><h2>Tots els campions</h2><input id="gq" placeholder="Busca un campió" style="margin-bottom:10px" oninput="guideFilter(this.value)"><div class="cg" id="gall">${all.map(c => `<button data-n="${esc(c.n.toLowerCase())}" onclick="openGuide('${esc(c.id)}')">${imgId(c.id)}${esc(c.n)}</button>`).join("")}</div></div>`;
  showData($("#tGuies"), "guides", "", d => `<div class="card"><h2>Els teus campions</h2><div class="cg">${(d.champs || []).map(id => `<button onclick="openGuide('${esc(id)}')">${imgId(id)}${esc(nameId(id))}</button>`).join("") || `<p class="muted">Encara no n'hi ha.</p>`}</div></div>` + allHtml);
}
function guideFilter(v){ v = v.toLowerCase(); document.querySelectorAll("#gall button").forEach(b => b.style.display = b.dataset.n.includes(v) ? "" : "none"); }
// the abilities, in Riot's own clips (the ones on the champion's page), played here
function abilVids(id){
  idx(); const k = keyOfId[String(id).toLowerCase()]; if (!k) return "";
  const n = String(k).padStart(4, "0"), u = (key, ext) => `https://d28xe8vt774jo5.cloudfront.net/champion-abilities/${n}/ability_${n}_${key}1.${ext}`;
  return `<div class="card"><h2>Habilitats</h2><div class="avs">${["P", "Q", "W", "E", "R"].map(key => `<figure><video controls playsinline preload="metadata" muted><source src="${u(key, "webm")}" type="video/webm"><source src="${u(key, "mp4")}" type="video/mp4"></video><figcaption>${key === "P" ? "Passiva" : key}</figcaption></figure>`).join("")}</div></div>`;
}
// videos of the champion on YouTube, played inside the app
const VID_KIND = [["guide", "Guies"], ["proview", "Partides de pros"], ["plays", "Jugades"]];
function vidsHTML(v){
  if (!v) return "";
  const parts = VID_KIND.filter(([k]) => (v[k] || []).length).map(([k, t]) => `<h3>${t}</h3><div class="yvs">${v[k].slice(0, 6).map(x => `<button class="yv" onclick="playYT('${esc(x.id)}')"><img src="https://i.ytimg.com/vi/${esc(x.id)}/mqdefault.jpg" alt=""><span>${esc(x.title || "")}</span></button>`).join("")}</div>`);
  return parts.length ? `<div class="card"><h2>Vídeos</h2>${parts.join("")}</div>` : "";
}
function playYT(id){
  if (window.RM?.playVideo) { RM.playVideo(id); return; }
  // in a browser (tests): a frame on top
  const d = document.createElement("div"); d.className = "ytov"; d.innerHTML = `<button onclick="this.parentNode.remove()">✕</button><iframe src="https://www.youtube-nocookie.com/embed/${id}?autoplay=1" allow="autoplay; fullscreen" allowfullscreen></iframe>`; document.body.appendChild(d);
}
async function openGuide(id){
  const el = openPage(nameId(id), `<p class="muted">Carregant la guia… Si és la primera vegada d'aquest campió, l'ordinador la fa ara (uns segons).</p>`);
  const render = g => {
    let h = "";
    const ai = g.ai && !g.ai.error ? g.ai : null, b = g.bench;
    if (ai) {
      if (ai.role) h += `<div class="card"><p>${esc(ai.role)}</p></div>`;
      if ((ai.tips || []).length) h += `<div class="card"><h2>Consells</h2><ul class="tips">${ai.tips.map(t => `<li>${esc(t)}</li>`).join("")}</ul></div>`;
      if ((ai.combos || []).length) h += `<div class="card"><h2>Combos</h2>${ai.combos.map(c => `<p><b>${esc(c.n || c.name || "")}</b><br><span class="chips">${(c.s || c.steps || []).map(x => `<span class="chip">${esc(x)}</span>`).join("")}</span>${c.how ? `<br><small class="muted">${esc(c.how)}</small>` : ""}</p>`).join("")}</div>`;
      if (ai.spikes) h += `<div class="card"><h2>Moments forts</h2><p>${esc(ai.spikes)}</p></div>`;
      if (ai.practice) h += `<div class="card"><h2>Per practicar</h2><p>${esc(ai.practice)}</p></div>`;
    }
    if (b) {
      h += `<div class="card"><h2>Els Challengers (${b.games} partides)</h2><div class="kv"><div><span>Victòries</span><b>${b.wr}%</b></div><div><span>KDA</span><b>${(+b.k).toFixed(1)}/${(+b.d).toFixed(1)}/${(+b.a).toFixed(1)}</b></div><div><span>CS al 10</span><b>${(+b.cs10).toFixed(0)}</b></div></div>
        ${b.spells ? `<p>Encanteris: <b>${esc(b.spells.replace("+", " + "))}</b></p>` : ""}${b.skills ? `<p>Habilitats: <b>${esc(b.skills)}</b></p>` : ""}
        ${(b.build || []).length ? `<p>Objectes:</p><div class="chips">${b.build.map(i => `<img src="https://ddragon.leagueoflegends.com/cdn/${ver}/img/item/${i}.png" style="width:38px;height:38px;border-radius:8px" alt="">`).join("")}</div>` : ""}</div>`;
    }
    h += abilVids(id) + vidsHTML(g.vids);
    return h || `<div class="card"><p class="muted">${g.ai?.error ? esc(g.ai.error) : "No hi ha guia d'aquest campió: a l'ordinador falta la clau de Gemini (Ajustos) per fer-la."}</p></div>`;
  };
  const c = cached("guide", id); if (c) el.innerHTML = render(c);
  try { const g = await ask("guide", id); if (!$("#page").hidden) $("#pBody").innerHTML = render(g); } catch (e) { if (!c) $("#pBody").innerHTML = noPC; }
}

// ---------- More: lore, Best plays, friends, study ----------
function drawMes(){
  const up = window.RM?.relayUp ? RM.relayUp() : null, vc = window.RM?.version ? RM.version() : 0;
  const vtxt = vc ? `${Math.floor(vc / 10000)}.${Math.floor(vc / 100) % 100}.${vc % 100}` : "";
  $("#tMes").innerHTML = `<p class="muted" style="margin:0 0 10px">${vtxt ? `App ${vtxt}` : ""}${up == null ? "" : `${vtxt ? " · " : ""}Connexió amb el PC: ${up ? "🟢 MQTT (xifrada)" : "🟠 ntfy.sh (MQTT no connecta)"}`}</p>` + `<div class="menu"><button onclick="openLore()">📜 Lore dels campions</button><button onclick="openMap()">🗺 Mapa de Runaterra</button><button onclick="openPlays()">🎬 Best plays</button><button onclick="openMeta()">📊 Meta dels Challengers</button><button onclick="openFriends()">👥 Amics</button><button onclick="openStudy()">🧠 Repàs</button></div>`;
}
// ---------- Best plays: yours (recorded by the PC) and the shared ranking ----------
async function openPlays(){
  const el = openPage("Best plays", `<p class="muted">Carregant…</p>`);
  const fmtT = t => `${Math.floor(t / 60)}:${String(Math.floor(t % 60)).padStart(2, "0")}`;
  const card = (p, mine) => `<div class="card play"><div class="li" style="margin:0">${imgId(p.champ || p.c)}<div class="x"><b>${esc(p.title || p.t || "")}</b>
      <small>${mine ? `${esc(String(p.date || "").slice(0, 10))} · minut ${fmtT(p.t)}${p.kills ? ` · ${p.kills} kill${p.kills > 1 ? "s" : ""}` : ""}` : `${esc(p.n || "")}${p.w ? " · " + esc(p.w) : ""}`}</small></div><span class="tier">${p.score ?? p.s}</span></div>
    ${mine && p.why ? `<p class="muted" style="margin:8px 0 0;font-size:.8rem">${esc(p.why)}</p>` : ""}
    ${mine ? `<div class="pv" data-k="${esc(p.stamp)}:${p.n}" data-stamp="${esc(p.stamp)}" data-file="${esc(p.file || "")}"><button onclick="${DRIVE ? "playDrive(this)" : `playVid('${esc(p.stamp)}:${p.n}', this)`}">▶ Veure la jugada</button></div>` : ""}</div>`;
  const render = d => {
    if (d.error) return `<div class="card"><p class="warn">${esc(d.error)}</p></div>`;
    DRIVE = d.drive || null;
    if (DRIVE) try { localStorage.setItem("drive", JSON.stringify(DRIVE)); } catch (e) {}
    let h = `<h2 style="margin:4px 0 10px">Les teves</h2>`;
    if (!DRIVE) h += `<p class="muted" style="font-size:.8rem">Per veure-les directament del Google Drive (sense copiar-les al mòbil ni necessitar l'ordinador), enganxa l'enllaç de la carpeta a la pestanya Best plays de l'ordinador.</p>`;
    h += (d.mine || []).length ? d.mine.slice(0, 30).map(p => card(p, true)).join("") : `<div class="card"><p class="muted">${d.on === false ? "A l'ordinador no està activat enregistrar jugades (pestanya Best plays del PC)." : "Encara no tens cap jugada de 80 o més."}</p></div>`;
    if (d.pending) h += `<p class="muted">${d.pending} jugada${d.pending > 1 ? "es" : ""} encara esperant la nota de la IA (o per sota de 80).</p>`;
    const r = d.ranking?.plays || [];
    if (r.length) h += `<h2 style="margin:18px 0 10px">Rànquing</h2>` + r.slice(0, 20).map(p => card(p, false)).join("");
    return h;
  };
  try { window.RM?.vidClear && RM.vidClear(); } catch (e) {} // nothing kept on the phone: they're on Drive
  const c = cached("plays"); if (c) el.innerHTML = render(c);
  try { const d = await ask("plays"); if (!$("#page").hidden) $("#pBody").innerHTML = render(d); } catch (e) { if (!c) $("#pBody").innerHTML = noPC; }
}
// ---- the videos straight from Google Drive (the folder shared "anyone with the link"; read with the Google key) ----
let DRIVE = (() => { try { return JSON.parse(localStorage.getItem("drive") || "null"); } catch (e) { return null; } })();
const DAPI = "https://www.googleapis.com/drive/v3/files";
async function driveFind(parent, name){
  const k = "drv:" + parent + "/" + name, c = localStorage.getItem(k); if (c) return c;
  const q = `'${parent}' in parents and name = '${name.replace(/'/g, "\\'")}' and trashed = false`;
  const r = await getJSON(`${DAPI}?q=${encodeURIComponent(q)}&fields=files(id,name)&pageSize=10&supportsAllDrives=true&includeItemsFromAllDrives=true&key=${DRIVE.key}`);
  const id = r.files?.[0]?.id || ""; if (id) localStorage.setItem(k, id); return id;
}
async function playDrive(btn){
  const box = btn.parentNode, stamp = box.dataset.stamp, file = box.dataset.file;
  box.innerHTML = `<small class="muted">Buscant-la al Drive…</small>`;
  try {
    const dir = await driveFind(DRIVE.folder, stamp); if (!dir) throw new Error("dir");
    const id = await driveFind(dir, file); if (!id) throw new Error("file");
    box.innerHTML = `<video src="${DAPI}/${id}?alt=media&key=${DRIVE.key}" controls autoplay playsinline style="width:100%;border-radius:10px;background:#000"></video>`;
    box.querySelector("video").onerror = () => { box.innerHTML = `<p class="warn">El Drive no deixa veure el vídeo: comprova que la carpeta està compartida com a "Qualsevol persona amb l'enllaç".</p>`; };
  } catch (e) {
    box.innerHTML = `<p class="warn">${e.message === "dir" || e.message === "file" ? "No trobo aquesta jugada a la carpeta del Drive (potser encara s'està pujant)." : "No puc llegir la carpeta del Drive. Comprova que està compartida com a \"Qualsevol persona amb l'enllaç\" i que la clau de Google per al Drive (al PC) té la Google Drive API."}</p><button onclick="playDrive(this)">Tornar-ho a provar</button>`;
  }
}
// the plays kept on the phone play here, with the computer off too; the ones not here yet come down one by one
const STORE = () => false; // nothing is kept on the phone
let vidQueue = [], vidBusy = "";
function vidsShow(){
  if (!STORE()) return;
  const boxes = [...document.querySelectorAll(".pv[data-k]")], keys = boxes.map(b => b.dataset.k);
  let have = []; try { have = JSON.parse(RM.vidHave(JSON.stringify(keys))); } catch (e) {}
  for (const b of boxes) if (have.includes(b.dataset.k)) vidPlayer(b, RM.vidSrc(b.dataset.k));
  vidQueue = keys.filter(k => !have.includes(k));
  vidNext();
}
function vidPlayer(box, src){ box.innerHTML = `<video src="${src}" controls playsinline preload="metadata" style="width:100%;border-radius:10px;background:#000"></video><small class="muted">✓ Desada al mòbil</small>`; }
function vidNext(){
  if (vidBusy || !vidQueue.length || (window.RM?.relayUp && !RM.relayUp())) return;
  vidBusy = vidQueue.shift();
  const box = document.querySelector(`.pv[data-k="${CSS.escape(vidBusy)}"]`);
  if (box) box.innerHTML = `<small class="muted">Baixant-la al mòbil…</small>`;
  RM.vidWant(vidBusy);
}
window.onVidSt = s => {
  const box = document.querySelector(`.pv[data-k="${CSS.escape(s.k)}"]`);
  if (s.done) { if (box) vidPlayer(box, s.src); }
  else if (s.error) { if (box) box.innerHTML = `<p class="warn">${esc(s.error)}</p><button onclick="playVid('${esc(s.k)}', this)">Tornar-ho a provar</button>`; }
  else { if (box) box.innerHTML = `<small class="muted">Baixant-la al mòbil… ${Math.round(100 * s.got / s.n)}%</small>`; return; }
  if (s.k === vidBusy) { vidBusy = ""; vidNext(); }
};
// a play's video: the PC sends it in pieces over MQTT; here they're put together and played
const vids = {};
window.onVid = d => {
  const v = vids[d.id]; if (!v) return;
  if (d.error) { v.box.innerHTML = `<p class="warn">${esc(d.error)}</p>`; vidDone(d.id); return; }
  v.n = d.n; v.last = Date.now();
  if (v.parts[d.i] == null) { v.parts[d.i] = d.c; v.got++; }
  v.box.querySelector("small").textContent = `Rebent el vídeo… ${Math.round(100 * v.got / d.n)}%`;
  if (v.got < d.n) return;
  // each piece on its own (a piece's base64 can end in padding)
  const bufs = v.parts.map(c => { const bin = atob(c), u8 = new Uint8Array(bin.length); for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i); return u8; });
  const url = URL.createObjectURL(new Blob(bufs, {type: "video/mp4"}));
  v.box.innerHTML = `<video src="${url}" controls autoplay playsinline style="width:100%;border-radius:10px;background:#000"></video>`;
  vidDone(d.id);
};
function vidDone(id){ const v = vids[id]; if (v) clearInterval(v.tick); delete vids[id]; }
// pieces that don't arrive (the public broker sometimes drops one) are asked for again; after a few tries, it gives up
function playVid(key, btn){
  if (STORE()) { const box = btn.parentNode; box.innerHTML = `<small class="muted">Baixant-la al mòbil…</small>`; vidQueue = vidQueue.filter(k => k !== key); if (vidBusy && vidBusy !== key) vidQueue.unshift(key); else { vidBusy = key; RM.vidWant(key); } return; }
  if (window.RM?.relayUp && !RM.relayUp()) { btn.parentNode.innerHTML = `<p class="warn">Els vídeos només arriben per MQTT, i ara el mòbil no hi està connectat.</p>`; return; }
  const box = btn.parentNode, id = "v" + Date.now().toString(36);
  box.innerHTML = `<small class="muted">L'ordinador prepara el vídeo…</small>`;
  const v = vids[id] = {box, key, parts: [], got: 0, n: 0, last: Date.now(), asks: 0, start: Date.now()};
  v.tick = setInterval(() => {
    if (!vids[id]) return;
    const quiet = Date.now() - v.last;
    if (!v.n) { // nothing yet: the PC may still be making the light version (it takes a while the first time)
      if (Date.now() - v.start > 90000) { box.innerHTML = `<p class="warn">El vídeo no ha arribat. Torna-ho a provar.</p>`; vidDone(id); }
      return;
    }
    if (quiet < 6000) return;
    if (v.asks >= 6) { box.innerHTML = `<p class="warn">El vídeo s'ha quedat a mitges (${Math.round(100 * v.got / v.n)}%). Torna-ho a provar.</p>`; vidDone(id); return; }
    const miss = []; for (let i = 0; i < v.n; i++) if (v.parts[i] == null) miss.push(i);
    v.asks++; v.last = Date.now();
    send({a: "get", w: "playvid", q: key, id, miss: miss.slice(0, 40).join(",")});
  }, 2000);
  send({a: "get", w: "playvid", q: key, id});
}
async function openMeta(pos){
  pos = pos || localStorage.getItem("metaPos") || "MIDDLE"; localStorage.setItem("metaPos", pos);
  const P = [["TOP", "Top"], ["JUNGLE", "Jungla"], ["MIDDLE", "Mid"], ["BOTTOM", "ADC"], ["UTILITY", "Suport"]];
  const el = openPage("Meta dels Challengers", `<p class="muted">Carregant…</p>`);
  const render = d => {
    const bar = `<div class="chips" style="margin-bottom:10px">${P.map(([k, n]) => `<button class="chip" style="${k === pos ? "outline:2px solid #c8aa6e" : ""}" onclick="openMeta('${k}')">${n}</button>`).join("")}</div>`;
    if (!d || !d.key) return bar + `<p class="muted">Cal la clau de Riot a l'ordinador.</p>`;
    const rows = (d.rows || []).filter(r => r.n >= 3).slice(0, 30);
    if (!rows.length) return bar + `<p class="muted">${d.busy ? "L'ordinador està llegint partides dels Challengers. Torna-ho a mirar d'aquí a una estona." : "Encara no hi ha partides llegides. Obre la pestanya Meta a l'ordinador."}</p>`;
    return bar + `<div class="card">${rows.map(r => `<div class="li" style="margin:0 0 6px">${imgId(r.c)}<div class="x"><b>${esc(nameId(r.c) || r.c)}</b><small>${r.n} partides · es tria al ${(100 * r.n / Math.max(1, d.games)).toFixed(1)}% · guanya el ${Math.round(100 * r.w / r.n)}%${r.n < 20 ? " (poques)" : ""}</small></div></div>`).join("")}</div>
      <p class="muted">${d.games} partides dels últims 14 dies dels Challenger i Grandmaster del teu servidor.</p>`;
  };
  const c = cached("meta", pos); if (c) el.innerHTML = render(c);
  try { const d = await ask("meta", pos); if (!$("#page").hidden) $("#pBody").innerHTML = render(d); } catch (e) { if (!c) $("#pBody").innerHTML = noPC; }
}
const ST_TXT = {game: "🎮 En partida", select: "🧩 Seleccionant", queue: "⏳ En cua", online: "🟢 Connectat", offline: "⚫ Desconnectat"};
async function openFriends(){
  const el = openPage("Amics", `<p class="muted">Carregant…</p>`);
  const render = d => {
    const live = {}; for (const l of d.live || []) live[l.id.toLowerCase()] = l;
    return (d.rows || []).map(r => { const g = (r.games || []).filter(x => !x.remake), w = g.filter(x => x.win).length, l = live[String(r.riot_id).toLowerCase()];
      return `<div class="card"><b>${esc(String(r.riot_id).split("#")[0])}</b>${r.me ? " <small class=muted>(tu)</small>" : ""}${l ? `<br><small>${ST_TXT[l.status] || ""}${l.champ ? " amb " + esc(l.champ) : ""}</small>` : ""}
        <p>${r.rank ? `<span class="tier">${TIER_CA[r.rank.tier] || r.rank.tier} ${DIV[r.rank.rank] || ""} · ${r.rank.leaguePoints ?? r.rank.lp ?? ""} LP</span> · ` : ""}${g.length ? `${w}V – ${g.length - w}D els últims 7 dies` : "Sense partides aquesta setmana"}</p></div>`; }).join("") || `<p class="muted">Afegeix amics a la pestanya Amics de l'ordinador.</p>`;
  };
  const c = cached("friends"); if (c) el.innerHTML = render(c);
  try { const d = await ask("friends"); if (!$("#page").hidden) $("#pBody").innerHTML = render(d); } catch (e) { if (!c) $("#pBody").innerHTML = noPC; }
}
async function openStudy(){
  let d = cached("study");
  try { d = await ask("study"); } catch (e) {}
  if (d?.url) location.href = d.url; else openPage("Repàs", noPC);
}

// ---------- Lore (straight from Riot's sites: no computer needed) ----------
const L_UNI = "https://universe-meeps.leagueoflegends.com/v1/es_es";
function openLore(){
  idx();
  const list = Object.entries(champs).sort((a, b) => a[1].n.localeCompare(b[1].n));
  const el = openPage("Lore", `<input id="lq" placeholder="Busca un campió" style="margin-bottom:10px"><div class="cg" id="lg">${list.map(([k, c]) => `<button data-n="${esc(c.n.toLowerCase())}" onclick="openChampLore('${c.id}')"><img src="${pic(k)}" alt="">${esc(c.n)}</button>`).join("")}</div>`);
  $("#lq").addEventListener("input", e => { const v = e.target.value.toLowerCase(); document.querySelectorAll("#lg button").forEach(b => b.style.display = b.dataset.n.includes(v) ? "" : "none"); });
}
const loreSlug = id => id === "MonkeyKing" ? "wukong" : id.toLowerCase();
async function openChampLore(id){
  const el = openPage(nameId(id), `<p class="muted">Carregant la història…</p>`);
  let u = null, dd = null;
  try { u = await getJSON(`${L_UNI}/champions/${loreSlug(id)}/index.json`); } catch (e) {}
  try { const vv = ver || (await getJSON("https://ddragon.leagueoflegends.com/api/versions.json"))[0]; dd = Object.values((await getJSON(`https://ddragon.leagueoflegends.com/cdn/${vv}/data/es_ES/champion/${id}.json`)).data)[0]; } catch (e) {}
  if ($("#page").hidden) return;
  const strip = html => String(html || "").replace(/<\/p>/g, "\n").replace(/<br\s*\/?>/g, "\n").replace(/<[^>]+>/g, "").replace(/&nbsp;/g, " ").replace(/&amp;/g, "&").replace(/&quot;/g, '"').replace(/&#39;/g, "'").split("\n").map(x => x.trim()).filter(Boolean);
  const c = u?.champion, bio = strip(c?.biography?.full || c?.biography?.short || dd?.lore || "");
  const skins = (dd?.skins || []).filter(s => s.num !== undefined);
  const name = c?.name || dd?.name || nameId(id), title = c?.title || dd?.title || "";
  // the relations: every champion the official story names, with its sentences
  const sents = bio.flatMap(p => p.split(/(?<=[.!?…])\s+/)), rel = (u?.["related-champions"] || []).map(r => r.name);
  const found = [];
  for (const [k, ch] of Object.entries(champs)) {
    if (ch.id === id) continue;
    const re = new RegExp("(?<![A-Za-zÀ-ÿ'])" + ch.n.replace(/[.*+?^$()|[\]\\]/g, "\\$&") + "(?![A-Za-zÀ-ÿ'])");
    const hits = sents.filter(s => { const m = s.match(re); return m && !(ch.n.length <= 2 && m.index === 0); });
    if (hits.length || rel.includes(ch.n)) found.push({k, ch, hits});
  }
  let h = `<div style="height:220px;margin:0 -14px 12px;background:url('https://ddragon.leagueoflegends.com/cdn/img/champion/splash/${id}_0.jpg') center 20%/cover;display:flex;align-items:flex-end" id="lban"><div style="padding:14px;background:linear-gradient(0deg,var(--bg),transparent);width:100%"><div class="big2">${esc(name)}</div><i class="muted">${esc(title)}</i></div></div>`;
  if (c?.biography?.quote) h += `<div class="card"><i>«${esc(strip(c.biography.quote).join(" "))}»</i></div>`;
  if (skins.length > 1) h += `<div class="card"><h2>Skins</h2><div style="display:flex;gap:8px;overflow-x:auto">${skins.map(s => `<img src="https://ddragon.leagueoflegends.com/cdn/img/champion/loading/${id}_${s.num}.jpg" style="height:170px;border-radius:10px" alt="" onclick="$('#lban').style.backgroundImage='url(https://ddragon.leagueoflegends.com/cdn/img/champion/splash/${id}_${s.num}.jpg)'" onerror="this.remove()">`).join("")}</div></div>`;
  if (found.length) h += `<div class="card"><h2>Relacions</h2>${found.slice(0, 12).map(f => `<p><b onclick="openChampLore('${f.ch.id}')"><img src="${pic(f.k)}" style="width:26px;height:26px;border-radius:50%;vertical-align:middle"> ${esc(f.ch.n)}</b>${f.hits.length ? "<br>" + f.hits.slice(0, 2).map(s => `<small>«${esc(s)}»</small>`).join("<br>") : ""}</p>`).join("")}</div>`;
  h += `<div class="card"><h2>Història</h2>${bio.map(p => `<p>${esc(p)}</p>`).join("") || `<p class="muted">No s'ha pogut llegir.</p>`}</div>`;
  $("#pBody").innerHTML = h;
}
function openMap(){
  const R = window.LORE_REGIONS_APP;
  openPage("Mapa de Runaterra", `<div style="overflow-x:auto;margin:0 -14px"><svg viewBox="0 0 1875 916" style="width:900px;height:auto;display:block"><image href="runeterra.jpg" width="1875" height="916"/>${Object.entries(R).filter(([, r]) => r.p).map(([k, r]) => `<circle cx="${r.p[0]}" cy="${r.p[1]}" r="60" fill="transparent" stroke="${r.c}" stroke-width="6" onclick="openRegion('${k}')"/>`).join("")}</svg></div><p class="muted">Llisca el mapa i toca una regió, o tria-la aquí:</p><div class="chips">${Object.entries(R).map(([k, r]) => `<span class="chip" style="border:1px solid ${r.c}" onclick="openRegion('${k}')">${esc(r.n)}</span>`).join("")}<span class="chip" onclick="openRegion('bandle-city')">Ciutat de Bandle</span><span class="chip" onclick="openRegion('runeterra')">Sense regió</span></div><div id="reg" style="margin-top:12px"></div>`);
}
// when Riot's site doesn't answer: the region of each champion in the official lore (as on the computer)
const LORE_FAC_FB = {freljord: "Anivia Ashe Aurora Braum Gnar Gragas Lissandra Nunu Olaf Ornn Sejuani Trundle Tryndamere Udyr Volibear", demacia: "Fiora Galio Garen JarvanIV Kayle Lucian Lux Morgana Poppy Quinn Shyvana Sona Sylas Vayne XinZhao", noxus: "Ambessa Briar Cassiopeia Darius Draven Katarina Kled LeBlanc Mel Mordekaiser Rell Riven Samira Sion Swain Talon Vladimir", ionia: "Ahri Akali Hwei Irelia Ivern Jhin Karma Kayn Kennen LeeSin Lillia MasterYi Rakan Sett Shen Syndra Varus Wukong Xayah Yasuo Yone Yunara Zed", piltover: "Caitlyn Camille Ezreal Heimerdinger Jayce Orianna Seraphine Vi", zaun: "Blitzcrank DrMundo Ekko Janna Jinx Renata Singed Twitch Urgot Viktor Warwick Zac Zeri Ziggs", bilgewater: "Fizz Gangplank Graves Illaoi MissFortune Nautilus Nilah Pyke TahmKench TwistedFate", "shadow-isles": "Elise Gwen Hecarim Kalista Karthus Maokai Thresh Viego Yorick", targon: "Aphelios AurelionSol Diana Leona Pantheon Soraka Taric Zoe", shurima: "Akshan Amumu Azir KSante Naafiri Nasus Rammus Renekton Sivir Taliyah Xerath", ixtal: "Malphite Milio Neeko Nidalee Qiyana Rengar Skarner Zyra", void: "BelVeth ChoGath KaiSa Kassadin KhaZix KogMaw Malzahar RekSai VelKoz", "bandle-city": "Corki Lulu Rumble Teemo Tristana Veigar Vex Yuumi"};
let uniIndex = null;
async function openRegion(k){
  const r = window.LORE_REGIONS_APP[k] || {n: k === "bandle-city" ? "Ciutat de Bandle" : "Sense regió", c: "#b5c0c3"}, el = $("#reg");
  el.innerHTML = `<p class="muted">Carregant…</p>`;
  if (!uniIndex) { uniIndex = {}; try { const walk = v => { if (Array.isArray(v)) v.forEach(walk); else if (v && typeof v === "object") { if (v.slug && v["associated-faction-slug"]) uniIndex[v.slug] = v["associated-faction-slug"]; Object.values(v).forEach(walk); } }; walk(await getJSON(`${L_UNI.replace("es_es", "en_us")}/search/index.json`)); } catch (e) {} }
  const alias = {"mount-targon": "targon", "the-void": "void", unaffiliated: "runeterra", bandle: "bandle-city"};
  const fbOf = id => { for (const [r, l] of Object.entries(LORE_FAC_FB)) if (l.split(" ").some(x => x.toLowerCase() === id.toLowerCase())) return r; return "runeterra"; };
  const list = Object.entries(champs).filter(([, c]) => { const f = uniIndex[loreSlug(c.id)]; return (f ? alias[f] || f : fbOf(c.id)) === k; }).sort((a, b) => a[1].n.localeCompare(b[1].n));
  el.innerHTML = `<h2 style="color:${r.c}">${esc(r.n)} (${list.length})</h2><div class="cg">${list.map(([kk, c]) => `<button onclick="openChampLore('${c.id}')"><img src="${pic(kk)}" alt="">${esc(c.n)}</button>`).join("") || `<p class="muted">No s'ha pogut llegir la llista de Riot.</p>`}</div>`;
}
window.LORE_REGIONS_APP = {freljord: {n: "Freljord", c: "#8fc6e8", p: [532, 137]}, demacia: {n: "Demacia", c: "#d8c58a", p: [472, 321]}, noxus: {n: "Noxus", c: "#e0574a", p: [828, 233]},
  ionia: {n: "Jònia", c: "#e48ab8", p: [1279, 182]}, piltover: {n: "Piltover", c: "#e0aa45", p: [990, 437]}, zaun: {n: "Zaun", c: "#6cc47a", p: [990, 497]},
  bilgewater: {n: "Bilgewater", c: "#4fb0c6", p: [1301, 529]}, "shadow-isles": {n: "Illes de l'Ombra", c: "#45d1b5", p: [1408, 703]}, targon: {n: "Targon", c: "#9d90ee", p: [629, 694]},
  shurima: {n: "Shurima", c: "#e9bd62", p: [884, 675]}, ixtal: {n: "Ixtal", c: "#5cc78a", p: [1068, 655]}, void: {n: "El Buit", c: "#b06ad4", p: [1080, 835]}};

showTab(tab);
