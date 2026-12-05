"""The champions for the Android app (run by the build, .github/workflows/android.yml): names (Spanish, as the
client shows them in Spain) and small square pictures, put inside the app so its champion grid shows at once."""
import io, json, os, sys, urllib.request
from concurrent.futures import ThreadPoolExecutor
from PIL import Image

out = sys.argv[1]
os.makedirs(out, exist_ok=True)
get = lambda u: urllib.request.urlopen(u, timeout=30).read()
ver = json.loads(get("https://ddragon.leagueoflegends.com/api/versions.json"))[0]
data = json.loads(get(f"https://ddragon.leagueoflegends.com/cdn/{ver}/data/es_ES/champion.json"))["data"]
m = {c["key"]: {"id": c["id"], "n": c["name"]} for c in data.values()}

def icon(c):
    im = Image.open(io.BytesIO(get(f"https://ddragon.leagueoflegends.com/cdn/{ver}/img/champion/{c['id']}.png"))).convert("RGB")
    im.resize((80, 80), Image.LANCZOS).save(os.path.join(out, f"{c['key']}.webp"), "WEBP", quality=82)

with ThreadPoolExecutor(16) as ex:
    list(ex.map(icon, data.values()))
json.dump({"ver": ver, "map": m}, open(os.path.join(out, "champs.json"), "w"), ensure_ascii=False)
print(f"{len(m)} champions, Data Dragon {ver}")
