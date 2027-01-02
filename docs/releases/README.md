# News of each release

What a person reads when Aura offers them a new version. Each version tag needs two files here
before it is pushed, or the `Release` workflow refuses it:

- `vX.Y.Z.it.md`, in Italian
- `vX.Y.Z.en.md`, in English

At most 12 lines and 4096 bytes each, in plain words, with no bold, no links and no HTML: the
cockpit shows the text as it is. A pre-release such as `v1.3.0-rc1` needs files of its own. The `aura` image of that version carries
them as `/usr/share/aura/release/it.md` and `en.md`.

The text of the GitHub release is another one: the version's section in
[CHANGELOG.md](../../CHANGELOG.md).
