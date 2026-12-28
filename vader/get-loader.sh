#!/bin/bash
# get-loader.sh   download the RAM loader for the JieLi BR23 chip to private/br23loader.bin
# It runs in the chip's memory only. The tool accepts exactly this version.
set -eu
cd "$(dirname "$(readlink -f "$0")")/../private"
url=https://raw.githubusercontent.com/kagaimiq/jl-uboot-tool/c32b28e7a04f873f526ba929cb1bae9f05442fe9/data/loaderblobs/usb/br23loader.bin
curl -fsSL "$url" -o br23loader.new
echo "7384429e33ee1f340fbffe46aa928a0099c163e1374a40f6f9f27468a6f16ddf  br23loader.new" | sha256sum -c --quiet
mv br23loader.new br23loader.bin; echo "private/br23loader.bin is the known loader"
