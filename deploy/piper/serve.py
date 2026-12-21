import argparse
import json
import os
import socket
import subprocess
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

import imageio_ffmpeg
import onnxruntime
from piper_tts import PiperConfig, PiperVoice, SynthesisConfig


MODEL_NAMES = {"ru": "ru_RU-dmitri-medium", "en": "en_US-lessac-medium"}
MAX_REQUEST = 64 * 1024
MAX_PCM = 16 * 1024 * 1024
MAX_OGG = 5 * 1024 * 1024


def load_voice(path):
    settings = onnxruntime.SessionOptions()
    settings.intra_op_num_threads = 1
    settings.inter_op_num_threads = 1
    with path.with_suffix(".onnx.json").open(encoding="utf-8") as file:
        config = PiperConfig.from_dict(json.load(file))
    session = onnxruntime.InferenceSession(
        str(path), sess_options=settings, providers=["CPUExecutionProvider"]
    )
    return PiperVoice(session=session, config=config)


def synthesize(voice, text, ffmpeg):
    pcm = bytearray()
    for chunk in voice.synthesize(text, SynthesisConfig(length_scale=1.25)):
        audio = chunk.audio_int16_bytes
        if len(pcm) + len(audio) > MAX_PCM:
            raise ValueError("audio too large")
        pcm.extend(audio)
    if not pcm:
        raise ValueError("empty audio")

    encoded = subprocess.run(
        [
            ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
            "-f", "s16le", "-ar", str(voice.config.sample_rate), "-ac", "1",
            "-i", "pipe:0", "-threads", "1", "-c:a", "libopus", "-f", "ogg", "pipe:1",
        ],
        input=pcm,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
        timeout=5,
        check=True,
    ).stdout
    if not encoded or len(encoded) > MAX_OGG:
        raise ValueError("invalid recording size")
    return encoded


class PiperHandler(BaseHTTPRequestHandler):
    def setup(self):
        self.request.settimeout(5)
        super().setup()

    def log_message(self, *_):
        pass

    def reply(self, status, data=b"", content_type="text/plain"):
        try:
            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
        except OSError:
            pass

    def do_GET(self):
        if self.path == "/health":
            self.reply(200, b"ready\n")
        else:
            self.reply(404)

    def do_POST(self):
        if self.path != "/synthesize":
            self.reply(404)
            return

        try:
            length = int(self.headers.get("Content-Length", "0"))
            if not 0 < length <= MAX_REQUEST:
                self.reply(413)
                return
            payload = json.loads(self.rfile.read(length))
            voice = self.server.voices[payload["voice"]]
            text = payload["text"]
            if not isinstance(text, str) or not text.strip():
                raise ValueError("missing text")
        except (ValueError, KeyError, TypeError, OSError):
            self.reply(400)
            return

        try:
            audio = synthesize(voice, text, self.server.ffmpeg)
        except Exception:
            self.reply(503)
            return

        self.reply(200, audio, "audio/ogg")


def notify_ready():
    address = os.environ.get("NOTIFY_SOCKET")
    if address:
        if address.startswith("@"):
            address = "\0" + address[1:]
        with socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM) as channel:
            channel.sendto(b"READY=1", address)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--models", type=Path, required=True)
    parser.add_argument("--ffmpeg")
    parser.add_argument("--port", type=int, default=17839)
    args = parser.parse_args()

    voices = {
        language: load_voice(args.models / (name + ".onnx"))
        for language, name in MODEL_NAMES.items()
    }
    with HTTPServer(("127.0.0.1", args.port), PiperHandler) as server:
        server.voices = voices
        server.ffmpeg = args.ffmpeg or imageio_ffmpeg.get_ffmpeg_exe()
        notify_ready()
        server.serve_forever()


if __name__ == "__main__":
    main()
