#!/usr/bin/env bash
# shopify-snapshot.sh — download the public Shopify catalog for the one-time
# import into Veta (veta import shopify). Runs on the VM, which has internet;
# the veta container never does.
#
# Usage: deploy/scripts/shopify-snapshot.sh <dir> [--allow-fewer]
#
# Writes into <dir>:
#   products/page-N.json        products.json?limit=250&page=N until an empty page
#   collections.json            the shop's collections
#   collections/<handle>.json   the products of each collection (ids, handles)
#   images/<id>.<ext>           every product image
#   manifest.json               counts and the SHA-256 of every file (written last)
# Running it again only downloads what changed (curl -z). It fails when the
# shop lists fewer than MIN_PRODUCTS products (default 121) unless
# --allow-fewer is given.
#
# Environment: SHOP_URL (default https://shop.supellexhome.com), MIN_PRODUCTS.
# Requires curl, jq and sha256sum (apt-get install -y curl jq coreutils).
set -euo pipefail

SHOP_URL=${SHOP_URL:-https://shop.supellexhome.com}
MIN_PRODUCTS=${MIN_PRODUCTS:-121}
PAGE_LIMIT=250
MAX_PAGES=40

log() { printf '==> %s\n' "$*" >&2; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

usage() { die "usage: $0 <dir> [--allow-fewer]"; }

[[ $# -ge 1 && $# -le 2 ]] || usage
DIR=$1
ALLOW_FEWER=false
if [[ $# -eq 2 ]]; then
	[[ $2 == --allow-fewer ]] || usage
	ALLOW_FEWER=true
fi
[[ $SHOP_URL == https://* ]] || die "SHOP_URL must be https: $SHOP_URL"
[[ $MIN_PRODUCTS =~ ^[0-9]+$ ]] || die "MIN_PRODUCTS must be a number"
for cmd in curl jq sha256sum; do
	command -v "$cmd" >/dev/null || die "$cmd is required (apt-get install -y curl jq coreutils)"
done

mkdir -p "$DIR/products" "$DIR/collections" "$DIR/images"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# fetch URL OUT downloads URL into OUT through a temporary file, so OUT is
# never left half written. With OUT present, curl -z sends If-Modified-Since
# and leaves OUT alone on 304.
fetch() {
	local url=$1 out=$2 tmp
	tmp="$TMP/$(basename "$out").part"
	rm -f "$tmp"
	if [[ -f $out ]]; then
		curl -fsSL --retry 3 --retry-delay 2 --max-time 120 -R -z "$out" -o "$tmp" "$url"
	else
		curl -fsSL --retry 3 --retry-delay 2 --max-time 120 -R -o "$tmp" "$url"
	fi
	if [[ -f $tmp ]]; then
		mv -f "$tmp" "$out"
	fi
}

# fetch_json URL OUT is fetch for JSON documents, which must parse.
fetch_json() {
	fetch "$1" "$2"
	jq -e . "$2" >/dev/null || die "not JSON: $1"
}

log "products from $SHOP_URL"
page=1
while :; do
	(( page <= MAX_PAGES )) || die "more than $MAX_PAGES pages of products"
	out="$DIR/products/page-$page.json"
	fetch_json "$SHOP_URL/products.json?limit=$PAGE_LIMIT&page=$page" "$out"
	n=$(jq '.products | length' "$out")
	log "page $page: $n products"
	(( n > 0 )) || break
	page=$((page + 1))
done
# Pages left over from an earlier, longer run would duplicate products.
for f in "$DIR"/products/page-*.json; do
	num=${f##*/page-}
	num=${num%.json}
	if [[ $num =~ ^[0-9]+$ ]] && (( num > page )); then
		rm -f -- "$f"
	fi
done

products=$(jq -s '[.[].products[].id] | unique | length' "$DIR"/products/page-*.json)
variants=$(jq -s '[.[].products[].variants[].id] | unique | length' "$DIR"/products/page-*.json)
log "$products products, $variants variants"
if (( products < MIN_PRODUCTS )) && [[ $ALLOW_FEWER != true ]]; then
	die "only $products products (expected at least $MIN_PRODUCTS); check the shop or pass --allow-fewer"
fi

log "collections"
fetch_json "$SHOP_URL/collections.json?limit=$PAGE_LIMIT" "$DIR/collections.json"
jq -r '.collections[].handle' "$DIR/collections.json" | while IFS= read -r handle; do
	[[ $handle =~ ^[a-z0-9_-]+$ ]] || die "unexpected collection handle: $handle"
	cpage=1
	parts=()
	while :; do
		(( cpage <= MAX_PAGES )) || die "more than $MAX_PAGES pages in collection $handle"
		part="$TMP/$handle-$cpage.json"
		curl -fsSL --retry 3 --retry-delay 2 --max-time 120 -o "$part" \
			"$SHOP_URL/collections/$handle/products.json?limit=$PAGE_LIMIT&page=$cpage"
		jq -e . "$part" >/dev/null || die "not JSON: collection $handle page $cpage"
		[[ $(jq '.products | length' "$part") -gt 0 ]] || break
		parts+=("$part")
		cpage=$((cpage + 1))
	done
	if (( ${#parts[@]} == 0 )); then
		rm -f -- "$DIR/collections/$handle.json"
		continue
	fi
	jq -s '{products: [.[].products[] | {id, handle}] | unique_by(.id)}' "${parts[@]}" >"$TMP/$handle.json"
	mv -f "$TMP/$handle.json" "$DIR/collections/$handle.json"
	log "collection $handle: $(jq '.products | length' "$DIR/collections/$handle.json") products"
done

log "images"
count=0
while IFS=$'\t' read -r id src; do
	[[ $id =~ ^[0-9]+$ ]] || die "unexpected image id: $id"
	[[ $src == https://* ]] || die "unexpected image URL for $id: $src"
	path=${src%%\?*}
	ext=${path##*.}
	ext=${ext,,}
	case $ext in
	jpg | jpeg | png | webp | gif) ;;
	*) ext=jpg ;;
	esac
	fetch "$src" "$DIR/images/$id.$ext"
	count=$((count + 1))
done < <(jq -r -s '[.[].products[].images[] | [(.id | tostring), .src]] | unique_by(.[0]) | .[] | @tsv' "$DIR"/products/page-*.json)
log "$count images"

log "manifest"
(
	cd "$DIR"
	find products collections images collections.json -type f -print0 | sort -z | xargs -0 sha256sum
) | jq -R -s \
	--arg shop "$SHOP_URL" \
	--arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
	--argjson products "$products" \
	--argjson variants "$variants" \
	--argjson images "$count" \
	'{shop: $shop, generated_at: $at, products: $products, variants: $variants, images: $images,
	  files: (split("\n") | map(select(length > 0) | capture("^(?<sha256>[0-9a-f]{64})  (?<path>.+)$")) | map({(.path): .sha256}) | add // {})}' \
	>"$DIR/manifest.json.tmp"
mv -f "$DIR/manifest.json.tmp" "$DIR/manifest.json"
log "snapshot ready in $DIR ($products products, $variants variants, $count images)"
