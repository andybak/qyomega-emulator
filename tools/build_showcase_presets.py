"""Build the local QY100 ShowCase excerpt bank from the verified capture archive.

Usage: python3 tools/build_showcase_presets.py (requires mido).
The resulting file contains performed notes at the demo chords. Unknown slots
keep the firmware's empty header. No QY70 or user-bank data is used.
"""
import csv
import hashlib
import io
import struct
from collections import defaultdict, deque
from pathlib import Path
from zipfile import ZipFile

import mido

ROOT = Path(__file__).resolve().parents[1]
ARCHIVE = ROOT / "QY100 factory style excerpts.zip"
SHORT_NAMES = {2: "80sMixt", 3: "HardCore", 10: "BritRock", 20: "LatinRk",
               23: "70sHard2", 26: "AmercHR1", 30: "PowerMtl", 68: "SoulShf", 73: "RocknRol"}
SECTIONS = ["Intro", "Main A", "Main B", "Fill AB", "Fill BA", "Ending"]
# Local phrase numbers are allocated within these categories, in D1..C4 order.
CATEGORIES = [1, 2, 9, 13, 18, 19, 23, 24]
MIXER = {0: 138, 32: 146, 7: 170, 10: 178, 93: 194, 91: 202, 94: 210}
BAR = 4 * 480
HEADER = 546
STYLE_BASE = 0x200000


def delta(ticks):
    data = bytearray()
    while ticks:
        step = min(ticks, 4095)
        if step <= 31:
            data.append(0x80 | step)
        else:
            data.extend([0xa0 | (step >> 7), step & 127])
        ticks -= step
    return data


def note_event(gate, pitch, velocity):
    if gate < 2048:
        return bytes([0xd0 | (gate >> 7), gate & 127, pitch, velocity])
    return bytes([0xe0 | (gate >> 14), (gate >> 7) & 127, gate & 127, pitch, velocity])


def read_phrase(messages):
    pending = defaultdict(deque)
    events = []
    controls = {}
    program = 0
    pitchbend = 8192
    initial = None
    for order, (tick, msg) in enumerate(messages):
        if msg.type == "note_on" and msg.velocity:
            if initial is None:
                initial = program, controls.copy(), pitchbend
            pending[msg.note].append((tick, order, msg.velocity))
        elif msg.type in ("note_on", "note_off"):
            start, position, velocity = pending[msg.note].popleft()
            events.append((start, position, note_event(tick - start, msg.note, velocity)))
        elif msg.type == "program_change":
            program = msg.program
            if initial and tick:
                events.append((tick, order, bytes([0xfc, 1, controls.get(0, 0),
                                                   controls.get(32, 0), program])))
        elif msg.type == "control_change":
            controls[msg.control] = msg.value
            if initial and tick and msg.control not in (0, 32):
                events.append((tick, order, bytes([0xfb, msg.control, msg.value])))
        elif msg.type == "pitchwheel":
            pitchbend = msg.pitch + 8192
            if initial and tick:
                events.append((tick, order, bytes([0xfe, pitchbend & 127, pitchbend >> 7])))
    assert not any(pending.values())
    return initial, sorted(events)


def phrase(track, bars, initial, events):
    program, controls, bend = initial
    # Bypass chord conversion. These pitches have already been voiced by the QY100.
    prefix = bytearray(b"ShowCase    ")
    prefix.extend([bars-1, 0x1c, controls.get(0, 0), controls.get(32, 0), program,
                   127, 0, 3 if track in (2, 3) else 7, 3, 0, 0, 0, 3, 0xb5])
    data = prefix + b"\xf0\x00"
    # Each section restores its own mixer state on its first clock.
    for cc in (1, 7, 10, 11, 64, 71, 72, 73, 74, 91, 93, 94):
        if cc in controls:
            data.extend([0xfb, cc, controls[cc]])
    data.extend([0xfe, bend & 127, bend >> 7])
    last = 0
    for tick, _, event in events:
        data.extend(delta(tick - last))
        data.extend(event)
        last = tick
    return data + delta(bars * BAR - last) + b"\xf2"


def build():
    flash = (ROOT / "sequencer_flash.bin").read_bytes()
    if hashlib.sha256(flash).hexdigest() != "56cfa7696e1c24a314bfc7a4b368e260ca606857f3936c2b76ef7fb6c8c25d11":
        raise ValueError("expected the v1.37 update image")
    # The first verified archive omitted channel 9 in five sections. The second
    # also contains the 66 subsequently identified drum notes and their audit.
    if hashlib.sha256(ARCHIVE.read_bytes()).hexdigest() not in {
        "dd8aa52e8776598bcfb3a23b93c0e1805f1407025fea454f4bab90f3288ea164",
        "53e16d8d2552b193eaf31ac08164343bb2a792cd73ba9a961e13eb39648277ec",
    }:
        raise ValueError("expected the verified ShowCase capture archive")
    template = flash[0x16dc4:0x16dc4+HEADER]
    headers = [bytearray(template) for _ in range(128)]
    groups = defaultdict(list)
    selected = set()
    named = set()
    with ZipFile(ARCHIVE) as archive:
        for row in csv.DictReader(archive.read("sections.csv").decode().splitlines()):
            number, section = int(row["style"]), SECTIONS.index(row["section"])
            if (number, section) in selected:
                continue  # the second performance of RocknRol Fill AB
            selected.add((number, section))
            header = headers[number-1]
            midi = mido.MidiFile(file=io.BytesIO(archive.read(row["file"])))
            assert midi.ticks_per_beat == 480 and midi.type == 0
            channels = defaultdict(list)
            tick, tempo = 0, 500000
            for msg in midi.tracks[0]:
                tick += msg.time
                if msg.type == "set_tempo":
                    tempo = msg.tempo
                elif hasattr(msg, "channel"):
                    channels[msg.channel].append((tick, msg))
            bars = (tick + BAR - 1) // BAR
            if number not in named:
                header[6:14] = SHORT_NAMES[number].encode().ljust(8)
                struct.pack_into(">H", header, 0, round(600000000 / tempo))
            header[15+section] = bars-1
            for channel, messages in channels.items():
                track = channel-8
                assert 0 <= track < 8
                initial, events = read_phrase(messages)
                if initial is None:
                    continue
                program, controls, _ = initial
                if number not in named:
                    for cc, offset in MIXER.items():
                        if cc in controls:
                            header[offset+track] = controls[cc]
                    header[154+track] = program
                    header[162+track] = int(controls.get(0, 0) in (126, 127))
                flag = CATEGORIES[track] * 8 + 1
                slot = section * 8 + track
                header[21+slot], header[69+slot] = flag, len(groups[flag])
                groups[flag].append(phrase(track, bars, initial, events))
            named.add(number)
    assert len(selected) == 23 and named == set(SHORT_NAMES)
    bank = bytearray(0x100000)
    bank[0x100:0x300] = b"\xfe" * 0x200
    offset = 0x300 + sum(map(len, groups.values())) * 4
    index = 0
    for flag, records in sorted(groups.items()):
        bank[flag] = len(records)
        struct.pack_into(">H", bank, 0x100+2*flag, index)
        for record in records:
            struct.pack_into(">I", bank, 0x300+index*4, STYLE_BASE+offset)
            bank[offset:offset+len(record)] = record
            offset += len(record)
            index += 1
    assert offset <= len(bank)
    ph = bytearray(b"".join(headers).ljust(0x20000, b"\xff"))
    # Firmware checks a word from each address line of STY before enabling it.
    for i, address in enumerate([0] + [1 << n for n in range(1, 20)]):
        ph[0x1ff00+2*i:0x1ff02+2*i] = bank[address:address+2]
    output = ROOT / "showcase-excerpts.bin"
    temp = output.with_suffix(".bin.tmp")
    temp.write_bytes(ph + bank)
    temp.replace(output)
    print(f"{len(named)} presets, {len(selected)} sections, {index} phrases in {output.name}")


if __name__ == "__main__":
    build()
