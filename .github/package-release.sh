#!/usr/bin/env bash
set -euo pipefail
project=$1
tag=$2
out=$3
[[ $project == deployguard && $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp LICENSE README.md "$tmp/"
names=()
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  system=${target%/*}
  arch=${target#*/}
  stem="${project}_${tag}_${system}_${arch}"
  bin=$project
  if [[ $system == windows ]]; then bin+=.exe; fi
  CGO_ENABLED=0 GOOS=$system GOARCH=$arch go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$tag" -o "$tmp/$bin" .
  if [[ $system == windows ]]; then
    names+=("$stem.zip")
    (cd "$tmp" && zip -q "$out/$stem.zip" "$bin" LICENSE README.md)
  else
    names+=("$stem.tar.gz")
    tar -C "$tmp" -czf "$out/$stem.tar.gz" "$bin" LICENSE README.md
  fi
done
(cd "$out" && sha256sum "${names[@]}" > SHA256SUMS)
