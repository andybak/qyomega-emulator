# Soundfonts for the emulator's Sound menu

Any `.sf2`, `.sf3`, `.dls` or `.sfogg` file placed in this folder shows up in the page's sound
menu next to the built in synthesizer (reload the page after adding one). Nothing here is the
the unit's own sound: the real unit's samples are in a wave ROM that is not part of the firmware.

| File | What | Licence |
| --- | --- | --- |
| `GeneralUser-GS.sf2` | GeneralUser GS v2.0.3 by S. Christian Collins, 32,319,396 bytes. General MIDI plus Roland GS bank layout, no XG banks. Taken from https://github.com/mrbumpy409/GeneralUser-GS | GeneralUser GS License v2.0, text in `GeneralUser-GS-LICENSE.txt`: free for private and commercial use, in software projects, and to modify; no attribution required; the author asks that people do not link directly to the download files |

## Voice maps

`NAME.voicemap.json` beside `NAME.sf2` says which preset of that soundfont plays each of the
unit's XG variation voices and drum kits, so they sound distinct instead of falling back to the
base voice. Maps are included for GeneralUser GS and for SGM-V2.01 (the SGM soundfont itself is
not included). Build one for another GS style soundfont with

    python3 tools/buildvoicemap.py soundfonts/GeneralUser-GS.voicemap.json soundfonts/NAME.sf2 soundfonts/NAME.voicemap.json

It adapts the choices made for GeneralUser GS to the other font's presets; add a drum kit table
for the font to `DRUMS_BY_FONT` in the script first if its kits are not numbered like GeneralUser's.
