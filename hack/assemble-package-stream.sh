#!/bin/sh
# Assemble — and validate — the Crossplane package stream for provider-homeassistant.
#
# Crossplane reads a package from ONE tar entry only: the first entry whose
# basename is `package.yaml`. It concatenates the package metadata object and
# every CRD into that single multi-document stream; a sibling `/package/crds/`
# directory in the image is never read. Shipping only the metadata object would
# install a ProviderRevision with zero CRDs, no per-revision RBAC, and a
# crash-looping package-runtime pod.
#
# The script also fails if any CRD file is missing from the stream, so an
# incomplete package cannot be published. Both CI and the Dockerfile call it.
#
# Usage: sh hack/assemble-package-stream.sh <package-dir> <out-file>
#   <package-dir>  directory containing crossplane.yaml and crds/*.yaml
#   <out-file>     the multi-document stream to write
set -eu

pkgdir=${1:-}
out=${2:-}
if [ -z "$pkgdir" ] || [ -z "$out" ]; then
    echo "usage: assemble-package-stream.sh <package-dir> <out-file>" >&2
    exit 2
fi

meta="$pkgdir/crossplane.yaml"
crds="$pkgdir/crds"

[ -f "$meta" ] || { echo "assemble-package-stream: no such file: $meta" >&2; exit 1; }
[ -d "$crds" ] || { echo "assemble-package-stream: no such directory: $crds" >&2; exit 1; }

tmp="$out.tmp.$$"
trap 'rm -f "$tmp"' EXIT INT TERM

cat "$meta" > "$tmp"

n=0
for f in "$crds"/*.yaml; do
    [ -f "$f" ] || continue
    # A leading document separator keeps each CRD its own document even when
    # the controller-gen output starts with its own "---".
    printf -- '---\n' >> "$tmp"
    cat "$f" >> "$tmp"
    n=$((n + 1))
done

if [ "$n" -eq 0 ]; then
    echo "assemble-package-stream: $crds contains no *.yaml" >&2
    exit 1
fi

# Count anchored `kind:` lines so CRD description text cannot be mistaken for
# a document. `grep -c` exits 1 on zero matches, hence the `|| true`.
got=$(grep -c '^kind: CustomResourceDefinition' "$tmp" || true)
if [ "$got" -ne "$n" ]; then
    echo "assemble-package-stream: $crds holds $n CRD file(s) but the stream declares $got CustomResourceDefinition document(s)" >&2
    exit 1
fi

if [ "$(grep -c '^kind: Provider$' "$tmp" || true)" -ne 1 ]; then
    echo "assemble-package-stream: stream must contain exactly one 'kind: Provider' metadata document" >&2
    exit 1
fi

mv "$tmp" "$out"
trap - EXIT INT TERM
echo "assemble-package-stream: wrote $out (1 Provider + $n CustomResourceDefinition document(s))"
