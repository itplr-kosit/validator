#!/usr/bin/env bash
# Usage: bash check.sh REFERENCE GO_BINARY RUST_BINARY_OR_DASH NEW_OUTPUT_DIRECTORY
set -euo pipefail
ref=$(realpath "$1")
go=$(realpath "$2")
root=$(dirname "$(realpath "$0")")
work=$(realpath -m "$4")
mkdir "$work"
mkdir "$work/Java" "$work/Go" "$work/http"
engines=(Go)
if [[ "$3" != "-" ]]; then
    rust=$(realpath "$3")
    engines+=(Rust)
    mkdir "$work/Rust"
fi
cd "$work"
python3 -B "$root/parity/prepare.py" "$ref" inputs

# All three CLIs return the number of rejected documents.
for name in Java "${engines[@]}"; do
    case $name in
        Java) cmd=("$ref/jre/bin/java" -jar "$ref/validator.jar") ;;
        Go) cmd=("$go") ;;
        Rust) cmd=("$rust") ;;
    esac
    status=0
    "${cmd[@]}" -s "$ref/config/scenarios.xml" --serialize-report-input \
        -o "$work/$name" "$work"/inputs/*.xml > "$name.log" 2>&1 || status=$?
    if [[ "$status" != 149 ]]; then
        echo "Unexpected status $status from $name. See $work/$name.log" >&2
        exit 1
    fi
done
python3 -B "$root/parity/audit.py" "$work"

python3 -B "$root/http/reference.py" "$ref" "$work" "$work/reference" \
    > http/cli-http.json 2> http/reference.log
rc=0
for name in "${engines[@]}"; do
    binary="$go"
    if [[ "$name" == Rust ]]; then binary="$rust"; fi
    python3 -B "$root/http/check.py" "$binary" --scenarios "$ref/config/scenarios.xml" \
        --parity "$work" --http "$work/reference" > "http/$name.json" 2> "http/$name.log" || rc=1
done
python3 -B "$root/http/positions.py" "$work" "$work/reference" "$work/http"
exit "$rc"
