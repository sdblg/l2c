#!/usr/bin/env python3
"""
Read data/unrecognized_words.txt, count frequencies, and suggest Cyrillic
for the most frequent words. Output is suitable for adding to raw_corpus.txt.
"""

import sys
from pathlib import Path
from collections import Counter

# Default paths (from repo root)
REPO_ROOT = Path(__file__).resolve().parent.parent
DEFAULT_INPUT = REPO_ROOT / "data" / "unrecognized_words.txt"
DEFAULT_TOP = 50

# Simple Latin -> Cyrillic (matches engine fallback style for suggestion)
LATIN_TO_CYR = {
    "a": "а", "b": "б", "v": "в", "g": "г", "d": "д",
    "e": "э", "z": "з", "j": "ж", "i": "и", "k": "к", "l": "л",
    "m": "м", "n": "н", "o": "о", "p": "п", "r": "р",
    "s": "с", "t": "т", "u": "у", "f": "ф", "h": "х",
    "y": "и",
    "sh": "ш", "ch": "ч", "ts": "ц", "zh": "ж",
    "yu": "ю", "ya": "я", "ii": "ий",
}


def suggest_cyrillic(latin: str) -> str:
    """Naive Latin -> Cyrillic suggestion (edit as needed for raw_corpus)."""
    s = latin.lower().strip()
    if not s:
        return ""
    out = []
    i = 0
    while i < len(s):
        for size in (2, 1):
            if i + size <= len(s):
                chunk = s[i : i + size]
                if chunk in LATIN_TO_CYR:
                    out.append(LATIN_TO_CYR[chunk])
                    i += size
                    break
        else:
            out.append(s[i])
            i += 1
    return "".join(out)


def main():
    input_path = Path(sys.argv[1]) if len(sys.argv) > 1 else DEFAULT_INPUT
    top_n = int(sys.argv[2]) if len(sys.argv) > 2 else DEFAULT_TOP

    if not input_path.exists():
        print(f"File not found: {input_path}", file=sys.stderr)
        print("Usage: python suggest_corpus.py [unrecognized_words.txt] [top_n]", file=sys.stderr)
        sys.exit(1)

    words = []
    with open(input_path, encoding="utf-8") as f:
        for line in f:
            w = line.strip()
            if w:
                words.append(w)

    if not words:
        print("No words in file.")
        return

    counts = Counter(words)
    print(f"Total entries: {len(words)}  Unique: {len(counts)}")
    print(f"Top {top_n} — add/edit the Cyrillic column and paste into raw_corpus.txt\n")
    print(f"{'Count':>6}  {'Latin':<24}  Suggested Cyrillic")
    print("-" * 60)

    for lat, count in counts.most_common(top_n):
        cyr = suggest_cyrillic(lat)
        print(f"{count:>6}  {lat:<24}  {cyr}")

    # Also write a simple tab-separated file for bulk add
    out_path = input_path.parent / "suggested_for_corpus.txt"
    with open(out_path, "w", encoding="utf-8") as f:
        f.write("# Latin\tSuggested Cyrillic — review and add to raw_corpus.txt\n")
        for lat, count in counts.most_common(top_n):
            cyr = suggest_cyrillic(lat)
            f.write(f"{lat}\t{cyr}\n")
    print(f"\nWrote: {out_path}")


if __name__ == "__main__":
    main()
