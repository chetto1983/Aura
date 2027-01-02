"""Build a vertical video from a storyboard: reel.py STORYBOARD.json.

Each scene is an animated HTML page, a clip, or a clip with a page over it. Chromium draws the
pages frame by frame and FilmCraft puts everything together. SKILL.md says what the storyboard
holds.
"""

import asyncio
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile

from playwright.async_api import async_playwright

HERE = pathlib.Path(__file__).parent
WIDTH, HEIGHT, FPS = 1080, 1920, 30
TICKS = 254_016_000_000  # FilmCraft's ticks in a second
PAGES = 3

# The page's own clock is stopped and set by hand, so a slow machine drops no frame.
SEEK = """async (t) => {
  for (const a of document.getAnimations()) { a.pause(); a.currentTime = t * 1000 }
  if (window.render) await window.render(t)
}"""
READY = """async () => {
  await document.fonts.ready
  await Promise.all([...document.images].map((i) => i.decode().catch(() => {
    throw new Error('image not found: ' + i.getAttribute('src'))
  })))
}"""


def fail(message: str) -> None:
    raise SystemExit(f"reel: {message}")


def time_scenes(film: "FilmCraft", scenes: list[dict]) -> float:
    """Sets when each scene starts and how long it lasts: never less than its voice."""
    at = 0.0
    for scene in scenes:
        spoken = 0.0
        if scene.get("voice"):
            scene["voice_item"] = film.load(scene["voice"])
            spoken = film.seconds(scene["voice_item"]) + 0.6
        scene["frames"] = round(max(float(scene.get("seconds", 0)), spoken) * FPS)
        if scene["frames"] < FPS // 2:
            fail('a scene without a voice needs "seconds"')
        scene["at"] = at
        at += scene["frames"] / FPS
    return at


async def draw(scenes: list[dict], work: pathlib.Path) -> None:
    jobs: asyncio.Queue = asyncio.Queue()
    for index, scene in enumerate(scenes):
        if scene.get("html"):
            (work / f"scene-{index}").mkdir()
            for frame in range(scene["frames"]):
                jobs.put_nowait((index, scene, frame))

    async def painter(browser) -> None:
        page = await browser.new_page(viewport={"width": WIDTH, "height": HEIGHT})
        errors: list[str] = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        shown = None
        while not jobs.empty():
            index, scene, frame = jobs.get_nowait()
            if shown != index:
                await page.goto(pathlib.Path(scene["html"]).resolve().as_uri())
                await page.evaluate(READY)
                shown = index
            await page.evaluate(SEEK, frame / FPS)
            over = "clip" in scene
            kind = {"type": "png", "omit_background": True} if over else {"type": "jpeg", "quality": 95}
            name = f"{frame:04d}.{'png' if over else 'jpg'}"
            await page.screenshot(path=str(work / f"scene-{index}" / name), **kind)
            if errors:
                fail(f"{scene['html']}: {errors[0]}")

    async with async_playwright() as playwright:
        browser = await playwright.chromium.launch()
        await asyncio.gather(*(painter(browser) for _ in range(PAGES)))
        await browser.close()


class FilmCraft:
    """FilmCraft over its MCP server: `filmcraft-cli run` answers only when its input is closed."""

    def __init__(self) -> None:
        self.process = subprocess.Popen(
            ["filmcraft-cli", "mcp"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True
        )
        self.calls = 0
        hello = {"protocolVersion": "2025-03-26", "capabilities": {}, "clientInfo": {"name": "reel", "version": "1"}}
        self.ask("initialize", hello)
        self.send({"method": "notifications/initialized"})

    def send(self, message: dict) -> None:
        self.process.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
        self.process.stdin.flush()

    def ask(self, method: str, params: dict) -> dict:
        self.calls += 1
        self.send({"id": self.calls, "method": method, "params": params})
        for line in self.process.stdout:
            answer = json.loads(line)
            if answer.get("id") == self.calls:
                return answer.get("result") or fail(f"FilmCraft: {answer.get('error')}")
        fail("FilmCraft stopped")

    def run(self, command: str, **params):
        answer = self.ask("tools/call", {"name": "command_run", "arguments": {"id": command, "params": params}})
        text = answer["content"][0]["text"]
        if answer.get("isError"):
            fail(f"{command}: {text}")
        return json.loads(text)

    def load(self, path: str) -> int:
        found = self.run("file.import", paths=[str(pathlib.Path(path).resolve())])
        if found["errors"]:
            fail(f"{path}: {found['errors']}")
        return found["items"][0]

    def seconds(self, item: int) -> float:
        row = next(row for row in self.run("project.items")["rows"] if row["item"] == item)
        hours, minutes, seconds, frames = map(int, row["cells"]["Media Duration"].replace(";", ":").split(":"))
        return hours * 3600 + minutes * 60 + seconds + frames / FPS


def assemble(film: FilmCraft, board: dict, total: float, work: pathlib.Path) -> list[pathlib.Path]:
    scenes = board["scenes"]
    film.run("file.newSequence", name="Reel", width=WIDTH, height=HEIGHT, fps=FPS, video=2, audio=4)
    talk, filled = [], []
    for index, scene in enumerate(scenes):
        at, length = scene["at"], {"frame": scene["frames"]}
        if scene.get("clip"):
            placed = film.run(
                "timeline.place", item=film.load(scene["clip"]), track="V1", seconds=at, duration=length,
                sourceIn={"seconds": float(scene.get("from", 0))}, audio=bool(scene.get("sound")),
            )["clips"]
            filled.append(placed[0])
            if scene.get("sound"):
                talk += placed[1:]
        if scene.get("html"):
            first = next(iter(sorted((work / f"scene-{index}").iterdir())))
            item = film.run("file.importImageSequence", path=str(first))["items"][0]
            film.run("timeline.place", item=item, track="V2" if scene.get("clip") else "V1", seconds=at)
        if scene.get("voice"):
            talk += film.run("timeline.place", item=scene["voice_item"], track="A2", seconds=at + 0.25)["clips"]
    if filled:
        film.run("edit.deselectAll")
        film.run("clip.fillFrame", clips=filled)
    if talk:
        film.run("essentialSound.setType", clips=talk, type="dialogue")
    music = board.get("music", "auto")
    if music:
        if music == "auto":
            music = str(work / "music.wav")
            subprocess.run([sys.executable, HERE / "music.py", music, str(total)], check=True)
        clip = film.run(
            "timeline.place", item=film.load(music), track="A4", seconds=0,
            duration={"frame": round(total * FPS)}, video=False,
        )["clips"]
        film.run("essentialSound.setType", clips=clip, type="music")
        film.run("clip.audioGain", clips=clip, mode="set", db=-5)
        if talk:
            film.run("essentialSound.set", clips=clip, key="ducking.reduceDb", value=-9)
            film.run("essentialSound.generateDucking", clips=clip)
    out = pathlib.Path(board["out"]).resolve()
    out.parent.mkdir(parents=True, exist_ok=True)
    loud = {"loudnessLufs": -14} if talk or music else {}
    film.run(
        "file.exportMedia", path=str(out), format="h264", bitrateMode="crf", crf=20, wait=True,
        range="custom", startSeconds=0, endSeconds=total, **loud,
    )
    looks = []
    for index, scene in enumerate(scenes):
        # The opening frame is the cover; the others are seen once their movement is over.
        for share in (0, 0.5, 0.9) if index == 0 else (0.5, 0.9):
            look = work / f"look-{index}-{share}.png"
            when = scene["at"] + int(share * scene["frames"]) / FPS
            film.run("file.exportFrame", path=str(look), time=int(when * TICKS))
            looks.append(look)
    film.process.stdin.close()
    film.process.wait()
    return looks


async def contact_sheet(looks: list[pathlib.Path], out: pathlib.Path) -> None:
    page_file = looks[0].parent / "sheet.html"
    images = "".join(f'<img src="{look.name}" width=300>' for look in looks)
    page_file.write_text(f"<body style='margin:0;display:flex;flex-wrap:wrap;gap:8px;background:#777'>{images}")
    async with async_playwright() as playwright:
        browser = await playwright.chromium.launch()
        page = await browser.new_page(viewport={"width": 1532, "height": 600})
        await page.goto(page_file.as_uri())
        await page.screenshot(path=str(out), full_page=True)
        await browser.close()


def main() -> None:
    if len(sys.argv) != 2:
        fail("usage: reel.py STORYBOARD.json")
    board_file = pathlib.Path(sys.argv[1]).resolve()
    board = json.loads(board_file.read_text())
    os.chdir(board_file.parent)
    scenes = board.get("scenes") or fail('the storyboard has no "scenes"')
    for scene in scenes:
        if scene.get("say"):
            fail('"say" is for voice_generate: put the file it wrote in "voice"')
        named = [scene[key] for key in ("html", "clip", "voice") if scene.get(key)]
        if not scene.get("html") and not scene.get("clip"):
            fail('a scene needs "html", "clip" or both')
        for path in named:
            if not pathlib.Path(path).exists():
                fail(f"{path}: no such file")
    work = pathlib.Path(tempfile.mkdtemp(prefix=".reel-", dir=board_file.parent))
    try:
        film = FilmCraft()
        # How fast FilmCraft plays pictures, and how it counts a sound's frames.
        film.run("prefs.set", key="media.indeterminateTimebase", value=str(FPS))
        total = time_scenes(film, scenes)
        asyncio.run(draw(scenes, work))
        looks = assemble(film, board, total, work)
        out = pathlib.Path(board["out"]).resolve()
        sheet = board_file.with_name("sheet.png")
        asyncio.run(contact_sheet(looks, sheet))
    finally:
        shutil.rmtree(work)
    print(json.dumps({
        "video": str(out), "seconds": round(total, 1), "megabytes": round(out.stat().st_size / 1e6, 1),
        "look_at": str(sheet), "scenes": [{"at": round(s["at"], 1), "seconds": round(s["frames"] / FPS, 1)} for s in scenes],
    }, indent=1))


if __name__ == "__main__":
    main()
