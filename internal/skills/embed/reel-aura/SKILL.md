---
name: reel-aura
description: "Make a finished vertical video (9:16) from an idea: a reel, a short, a story, a TikTok, a video ad or promo, with moving titles, voice-over, music and the person's own clips or pictures, ready to post. Use it whenever somebody wants a video to publish, also when they only say what it should advertise. Italian triggers: «fammi un reel», «crea un video pubblicitario», «uno spot», «un video per Instagram/TikTok», «una storia», «uno short». Not for a single clip from a prompt (video_generate) nor for cutting one existing video (filmcraft-aura). Load it BEFORE writing the script or calling any video tool."
---

# A reel, from the idea to the file

One script does the work: `/skills/reel-aura/scripts/reel.py STORYBOARD.json`. You write the storyboard
and one small animated HTML page for each scene; it speaks the lines, draws every frame, adds music,
lowers it under the voice and exports an MP4 of 1080×1920. It costs nothing: no clip is generated.

**Deliver a video, not a plan.** When the subject is clear, choose the rest yourself, make the whole
reel, send it, and say in one line what can be changed. Ask first, once, only when you do not know
what is being advertised or what the person's own brand looks like and nothing tells you.

## 1. Gather before you write

- The person's own material comes first: logo, colours, photos, clips, screenshots, their site. An
  attachment or a library file becomes a file with `document_open`.
- **Invent no facts**: no prices, numbers, customers, reviews or promises that the person or their
  material did not give. On a drawn screen use plain example names
  and steps, and tell the person which words are yours.
- No phone, site or handle given? The last scene says "Scrivici", and you tell the person what to add.

## 2. Write the script

15 to 30 seconds, 4 to 6 scenes, one idea for each.

| Scene | What it does |
|---|---|
| 1, about 3 s | The problem or the surprise, in the viewer's own words. No greeting, no logo. |
| 2 | Who solves it. |
| 3 to 5 | One proof each, **shown** and not described: the screen, the product, the before and after. |
| last, about 4 s | Name, one line, one thing to do. |

- One short spoken sentence for each scene, at most 12 words, as people talk.
- A title has at most 6 words and is not a copy of the spoken sentence. The words inside a drawn
  card or phone do not count. The reel must be understood with the sound off.
- Write numbers and abbreviations in "say" as they are spoken: "ore otto", "due milioni".

## 3. Draw the scenes

A folder `/workspace/reels/<name>/` with one HTML file for each scene and a shared `style.css`. A page is
1080×1920 px. The script stops the page's clock and sets it for every frame:

- animate with CSS `@keyframes` or the Web Animations API, always `animation-fill-mode: both`; what
  CSS cannot do (a number that counts, text that types itself) goes in `window.render = (t) => {...}`,
  with `t` in seconds from the start of the scene;
- no `setTimeout`, no `requestAnimationFrame`, no `<video>`: they do not follow that clock;
- images and fonts are files in the folder, never links to a site. A font without a brand: copy one that `fc-list`
  shows and load it with `@font-face`.

What makes it look made by a person:

- **Keep clear** the top 220 px, the bottom 420 px and the right 120 px of everything that must be
  read: Instagram and TikTok draw over them. Backgrounds fill the page.
- Titles of 100 px or more, other text never under 38 px, strong contrast.
- **The first frame is the cover**: the title of scene 1 is already readable at t = 0.
- Something new moves at least every second, and the last half second of a scene is still.
- Two colours, plus white or cream, and two fonts for the whole reel, the brand's own if it has them.
- Draw real things: a phone, a chat, a card, a receipt, with real words in them. Not icons with
  slogans, not grey boxes.
- Move with a little overshoot, `cubic-bezier(.2,1.4,.4,1)`, .3 to .5 s, one element after the other.

```html
<!doctype html><link rel="stylesheet" href="style.css">
<h1><span>Lunedì,</span><br><span style="animation-delay:.1s">ore 8.</span></h1>
<div class="card" style="top:700px;animation-delay:.4s">…</div>
```
```css
body{margin:0;width:1080px;height:1920px;overflow:hidden;background:#f1e9de;color:#14202e;font-family:…}
h1{position:absolute;left:80px;right:120px;top:250px;margin:0;font-size:116px;line-height:1.05}
span{display:inline-block;animation:up .4s cubic-bezier(.2,1.4,.4,1) both}
.card{position:absolute;left:70px;width:890px;animation:up .45s cubic-bezier(.2,1.4,.4,1) both}
@keyframes up{from{transform:translateY(80px);opacity:0}}
```

In scene 1 give the title a negative `animation-delay` (`-.5s`), so that it is there at once.

## 4. Build it

```json
{
  "out": "/workspace/artifacts/reel.mp4",
  "speaker": "F1",
  "language": "it",
  "music": "auto",
  "scenes": [
    {"html": "1.html", "say": "Lunedì, ore otto. E la posta è già un disastro.", "seconds": 3.2},
    {"clip": "officina.mov", "from": 4, "html": "2.html", "say": "Da noi si lavora così.", "seconds": 4},
    {"clip": "intervista.mp4", "from": 12, "sound": true, "seconds": 5}
  ]
}
```

- A scene lasts `seconds`, or longer if its voice needs it. `html` over a `clip` is drawn on top of it:
  leave that page's background transparent. A clip fills the frame, whatever its shape.
- `sound: true` keeps the clip's own sound; otherwise it is silent.
- `speaker`: `F1` to `F5` are women, `M1` to `M5` men, and each speaks every `language` (`it`, `en`, `de`, `fr`, `es`...).
  The licence of this voice asks that people are told it is artificial: say so in the caption. For a voice recorded by the person give the scene `"voice": "file.wav"` in place of `say`. No voice at all is
  fine too.
- `music`: `"auto"` is a light track of our own, free of rights; a file of the person's; or `null`. Never take a
  song from the web: the platform mutes the reel. A song of the platform's own is added there, when posting.

Run it in the background (`shell_exec` hands it over by itself): about three times the reel's length, and some minutes more the
first time, while the voice is downloaded.

## 5. Look, then send

The script prints `look_at`, a sheet of frames in the order of the scenes: three of the first, which starts with the cover, and
two of each other. `read_file` it, and mend what you see:

- the first frame says nothing, or is empty;
- words cut, over each other, on two lines where one was meant, or in the zones to keep clear;
- a picture that does not say what the voice says;
- a scene that looks like the one before.

Then run it again. **Do not send a reel whose last sheet you have not looked at.** You cannot hear it:
say so, and ask the person to listen once before posting. Deliver with `send_file`, and add a caption for the post: a
first line with the words people would search, one or two lines, one thing to do, three to five hashtags.

---

The structure of the script (the problem first, one idea a scene, text readable without sound, the caption's first line) is adapted
and rewritten from *content-skills* by Vyral (https://github.com/vyralcontent/content-skills, MIT).
