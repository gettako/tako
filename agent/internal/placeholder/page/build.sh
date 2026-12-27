#!/bin/sh
# Builds ../page.html, the page of a domain that no service answers. Needs Node and the network.
set -eu
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

npm install --silent --no-save --prefix "$work" tailwindcss@4.3.5 @tailwindcss/cli@4.3.5
cp page.html page.css "$work"
"$work/node_modules/.bin/tailwindcss" --cwd "$work" -i "$work/page.css" -o "$work/out.css" --minify

node -e '
const { readFileSync, writeFileSync } = require("fs")
const [css, out] = process.argv.slice(1)
const page = readFileSync("page.html", "utf8")
const font = (_, name) => `data:font/woff2;base64,${readFileSync(`fonts/${name}.woff2`, "base64")}`
const style = readFileSync(css, "utf8").trim().replace(/\{([a-z]+(?:-[a-z]+)+|iosevka)\}/g, font)
writeFileSync(out, page.replace("{style}", () => style))
' "$work/out.css" ../page.html
