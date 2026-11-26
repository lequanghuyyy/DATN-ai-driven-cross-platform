"""Text to speech for the video tour, through Microsoft Edge's online voices (edge-tts).

    python -X utf8 tts_edge.py TEXT_FILE OUT_MP3 [VOICE]

The text is read from a UTF-8 FILE, not from the command line: Windows command lines lose characters such as the
Vietnamese "Đ". Only the text of the captions (explanations of the screen) is sent to the service.
"""
import asyncio
import pathlib
import sys

import edge_tts

text = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8").strip()
out = sys.argv[2]
voice = sys.argv[3] if len(sys.argv) > 3 else "vi-VN-HoaiMyNeural"


async def main() -> None:
    last = None
    for attempt in range(7):  # the service sometimes answers nothing; waiting a little longer each time recovers it
        try:
            await edge_tts.Communicate(text, voice).save(out)
            return
        except Exception as error:  # noqa: BLE001
            last = error
            await asyncio.sleep(1.5 * (attempt + 1))
    raise SystemExit(f"tts failed: {last}")


asyncio.run(main())
