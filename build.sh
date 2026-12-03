#!/usr/bin/env bash
# go-epub 一键构建：先打包前端，再交叉编译成单文件可执行程序
set -euo pipefail
cd "$(dirname "$0")"

VERSION="${VERSION:-1.0.0}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
BUILT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
OUT="dist"

LDFLAGS="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildAt=${BUILT}"

echo "==> 构建前端 (Vite + Nuxt UI)"
pushd web >/dev/null
if [ ! -d node_modules ]; then
  npm ci --no-audit --no-fund 2>/dev/null || npm install --no-audit --no-fund
fi
npm run build
popd >/dev/null

echo "==> 编译后端 (CGO_ENABLED=0，纯静态)"
mkdir -p "$OUT"
targets=(
  "linux/amd64"
  "linux/arm64"
  "windows/amd64"
)
for t in "${targets[@]}"; do
  os="${t%%/*}"
  arch="${t##*/}"
  name="go-epub-${os}-${arch}"
  [ "$os" = "windows" ] && name="${name}.exe"
  echo "    - ${name}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$LDFLAGS" -o "${OUT}/${name}" .
done

echo
ls -lh "$OUT"
echo "构建完成，产物位于 ${OUT}/"
