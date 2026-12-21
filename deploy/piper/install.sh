#!/usr/bin/env bash
set -euo pipefail

app_dir=$1
source_dir=$(cd -- "$(dirname -- "$0")" && pwd)
piper_dir="$app_dir/piper-service"
venv="$piper_dir/venv"
models="$piper_dir/models"
revision=f5b7f7cfcab751578ac223f7decb9781b72d676a
origin="https://huggingface.co/rhasspy/piper-voices/resolve/$revision"

for tool in python3 curl sha256sum; do
    if ! command -v "$tool" >/dev/null; then
        printf 'Piper requires %s on the server.\n' "$tool" >&2
        exit 1
    fi
done

if ! python3 -c 'import sys; sys.exit(sys.version_info < (3, 11))'; then
    printf 'Piper requires Python 3.11 or newer.\n' >&2
    exit 1
fi

umask 077
mkdir -p -- "$piper_dir" "$models"

bootstrap_pip() (
    local wheel_name=pip-26.3.1-py3-none-any.whl
    local checksum=5a08f47025d7d2502ca1434017098ba9ad26ab253cbfde8065aa4accc0d22afb
    local wheel_origin=https://files.pythonhosted.org/packages/81/58/267b69da183283de67d6f1567dca30b7725f556a5a96451a096e426097e4
    local temp_dir wheel
    temp_dir=$(mktemp -d "$piper_dir/.pip.XXXXXX")
    wheel="$temp_dir/$wheel_name"
    trap 'rm -f -- "$wheel"; rmdir -- "$temp_dir"' EXIT

    curl --fail --silent --show-error --location --retry 3 --connect-timeout 15 --max-time 180 \
        --output "$wheel" "$wheel_origin/$wheel_name"
    printf '%s  %s\n' "$checksum" "$wheel" | sha256sum --quiet --check
    PYTHONPATH="$wheel" "$venv/bin/python" -m pip --disable-pip-version-check install \
        --ignore-installed --no-index --no-deps "$wheel"
)

if ! "$venv/bin/python" -I -m pip --version >/dev/null 2>&1; then
    # Debian and Ubuntu can create the environment even when ensurepip is unavailable.
    python3 -m venv --without-pip "$venv"
    bootstrap_pip
fi
"$venv/bin/python" -I -m pip --disable-pip-version-check install --only-binary=:all: --no-cache-dir \
    -r "$source_dir/requirements.txt"
"$venv/bin/python" -c 'import imageio_ffmpeg, subprocess, sys
encoders = subprocess.check_output([imageio_ffmpeg.get_ffmpeg_exe(), "-hide_banner", "-encoders"], text=True)
sys.exit("Piper requires FFmpeg with libopus." if "libopus" not in encoders.split() else 0)'

fetch_model() (
    local relative=$1
    local checksum=$2
    local target="$models/${relative##*/}"
    if [ -f "$target" ] && printf '%s  %s\n' "$checksum" "$target" | sha256sum --quiet --check; then
        return
    fi

    local partial
    partial=$(mktemp "$target.XXXXXX")
    trap 'rm -f -- "$partial"' EXIT
    curl --fail --silent --show-error --location --retry 3 --connect-timeout 15 --max-time 180 \
        --output "$partial" "$origin/$relative"
    printf '%s  %s\n' "$checksum" "$partial" | sha256sum --quiet --check
    mv -fT -- "$partial" "$target"
)

fetch_model en/en_US/lessac/medium/en_US-lessac-medium.onnx 5efe09e69902187827af646e1a6e9d269dee769f9877d17b16b1b46eeaaf019f
fetch_model en/en_US/lessac/medium/en_US-lessac-medium.onnx.json f2b3fd2748ef96843101d2a2811cade306d4d57d58081123f9cb6625c4cde969
fetch_model ru/ru_RU/dmitri/medium/ru_RU-dmitri-medium.onnx f073356ebc4bd0f80c5af58df2953a5988bd5bdab1eb38635ce960b071fbefcb
fetch_model ru/ru_RU/dmitri/medium/ru_RU-dmitri-medium.onnx.json 6982afa54f24742af5bac838873bacde7418e103dc74ae1d160bc94c754494c7

install -m 0600 -- "$source_dir/serve.py" "$piper_dir/serve.py.next"
mv -fT -- "$piper_dir/serve.py.next" "$piper_dir/serve.py"
