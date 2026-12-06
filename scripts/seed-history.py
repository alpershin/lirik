"""Run from the repo root. Fills a lirik database with a made-up week of listening, for screenshots.

  python3 -I scripts/seed-history.py DATA/lirik.db
"""
import base64, io, json, random, sqlite3, sys, time
from PIL import Image, ImageDraw

SONGS = [
    ("Scarborough Fair", "The Night Shift", "Old Roads", "s1"),
    ("Greensleeves", "Mira Vale", "Harbour Lights", "s2"),
    ("Glasshouse", "Odd Hours", "Glasshouse", ((40, 40, 40), (200, 190, 170))),
    ("Northbound", "Ada Lune", "Maps", ((20, 60, 120), (120, 200, 230))),
    ("Saltwater Radio", "The Night Shift", "Low Tide", ((90, 20, 40), (240, 140, 80))),
    ("Kite Season", "Juniper & Co", "Kite Season", ((60, 110, 40), (230, 220, 120))),
    ("Slow Fireworks", "Ada Lune", "Maps", ((30, 10, 60), (250, 90, 150))),
    ("Concrete Garden", "Mira Vale", "Signals", ((70, 70, 80), (150, 200, 140))),
]
DEVICES = [("spotify", "Spotify", "Kitchen speaker", "speaker"), ("player", "YouTube", "Laptop", "computer"), ("player", "Spotify", "Phone", "phone")]

def art(c1, c2=None):
    if isinstance(c1, str):
        img = Image.open(f"source/demo/covers/{c1}.jpg").resize((96, 96))
        b = io.BytesIO()
        img.save(b, "JPEG", quality=80)
        return "data:image/jpeg;base64," + base64.b64encode(b.getvalue()).decode()
    img = Image.new("RGB", (96, 96))
    d = ImageDraw.Draw(img)
    for y in range(96):
        t = y / 95
        d.line((0, y, 96, y), fill=tuple(int(c1[i] * (1 - t) + c2[i] * t) for i in range(3)))
    d.ellipse((30, 30, 66, 66), outline=(255, 255, 255), width=3)
    b = io.BytesIO()
    img.save(b, "JPEG", quality=80)
    return "data:image/jpeg;base64," + base64.b64encode(b.getvalue()).decode()

db = sqlite3.connect(sys.argv[1])
random.seed(4)
now = int(time.time() * 1000)
arts = {s[0]: art(s[3]) if isinstance(s[3], str) else art(*s[3]) for s in SONGS}
weights = [9, 7, 6, 5, 4, 3, 3, 2]
for day in range(7):
    t = now - day * 86_400_000 - 10 * 3_600_000
    for _ in range(random.randint(12, 22)):
        title, artist, album, _ = random.choices(SONGS, weights)[0]
        kind, player, device, dk = random.choice(DEVICES)
        dur = random.randint(170, 260) * 1000
        listened = dur if random.random() < 0.8 else random.randint(30, 120) * 1000
        db.execute("""INSERT INTO plays (source_id, source_kind, session, player, device, device_kind, track_id, kind, title, artists, album,
            duration_ms, audio_ms, isrc, link, art, from_kind, from_name, from_link, shuffle, repeat, volume, started_at, last_seen_at, ended_at,
            listened_ms, start_position_ms, max_position_ms, pauses, seeks) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)""",
            (1, kind, "s", player, device, dk, title, "track", title, json.dumps([artist]), album, dur, 0, "", "", arts[title], "album", album, "",
             None, "off", 60, t, t + listened, t + listened, listened, 0, listened, 0, 0))
        t += dur + random.randint(0, 600_000)
db.commit()
