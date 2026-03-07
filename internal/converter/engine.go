package converter

import (
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Engine performs Latin to Cyrillic conversion using a bigram model and conservative fallback.
type Engine struct {
	// BigramData[prev_latin][current_latin] = cyrillic output for current in this context.
	BigramData map[string]map[string]string
	fallback   map[string]string
}

// NewEngine loads the bigram model from dataDir/bigram_data.csv.
// CSV format: prev_latin, current_latin, best_cyrillic [, weight]
func NewEngine(dataDir string) (*Engine, error) {
	path := filepath.Join(dataDir, "bigram_data.csv")
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	bigram := make(map[string]map[string]string)
	r := csv.NewReader(f)
	r.Read() // skip header

	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(row) < 3 {
			continue
		}
		prev := strings.TrimSpace(strings.ToLower(row[0]))
		lat := strings.TrimSpace(strings.ToLower(row[1]))
		cyr := strings.TrimSpace(row[2])
		if bigram[prev] == nil {
			bigram[prev] = make(map[string]string)
		}
		bigram[prev][lat] = cyr
	}

	return &Engine{
		BigramData: bigram,
		fallback:   conservativeFallback(),
	}, nil
}

func conservativeFallback() map[string]string {
	return map[string]string{
		"a": "а", "b": "б", "v": "в", "g": "г", "d": "д",
		"e": "э", "z": "з", "i": "и", "k": "к", "l": "л",
		"m": "м", "n": "н", "o": "о", "p": "п", "r": "р",
		"s": "с", "t": "т", "u": "у", "f": "ф", "h": "х",
		"y": "и",
		"ii": "ий", // suuliin -> сүүлийн
		"sh": "ш", "ch": "ч", "ts": "ц", "zh": "ж",
		"yu": "ю", "ya": "я",
	}
}

// Convert converts Latin text to Cyrillic. Splits into words, converts each word, applies fixSlang, then case.
func (e *Engine) Convert(input string) string {
	var out strings.Builder
	runes := []rune(input)
	prevLat := "null"
	prevCyr := "" // өмнөх хөрвүүлсэн кирилл үг (fixSlang-д эгшигний нийлэлтэд)
	i := 0
	for i < len(runes) {
		if !unicode.IsLetter(runes[i]) {
			out.WriteRune(runes[i])
			i++
			continue
		}
		start := i
		for i < len(runes) && unicode.IsLetter(runes[i]) {
			i++
		}
		wordRunes := runes[start:i]
		origWord := string(wordRunes)
		lowerWord := strings.ToLower(origWord)
		cyrWord := e.convertWord(lowerWord, prevLat)
		cyrWord = fixSlang(cyrWord, prevCyr)
		cyrWord = applyCase(origWord, cyrWord)
		out.WriteString(cyrWord)
		prevLat = lowerWord
		prevCyr = cyrWord
	}
	return out.String()
}

// convertWord applies lookup order and final linguistic rules.
//
// Lookup order:
//  1. Bigram(prev + current)
//  2. Unigram: BigramData["null"][latin] — standalone word lookup, always checked before fallback
//  3. Unigram: current under any prev
//  4. Character-by-character fallback, then suffix rules
//
// Suffix correction (applied to every result so humuus/suuliin map correctly):
//  - If word ends in 'и' and the character before is a vowel (а,е,ё,и,о,ө,у,ү,э), change final 'и' to 'й'.
//  - Replace all 'ии' with 'ий'.
func (e *Engine) convertWord(latin, prevLat string) string {
	var cyr string
	// 1. Bigram (prev + current)
	if m, ok := e.BigramData[prevLat]; ok {
		if c, found := m[latin]; found {
			cyr = c
			goto applyRules
		}
	}
	// 2. Unigram: standalone — always check before character-by-character fallback
	if m, ok := e.BigramData["null"]; ok {
		if c, found := m[latin]; found {
			cyr = c
			goto applyRules
		}
	}
	if m, ok := e.BigramData[""]; ok {
		if c, found := m[latin]; found {
			cyr = c
			goto applyRules
		}
	}
	// 3. Unigram: current exists under any prev
	for _, m := range e.BigramData {
		if c, found := m[latin]; found {
			cyr = c
			goto applyRules
		}
	}
	// 4. Character-by-character fallback
	cyr = e.fallbackWithIRules(latin)
applyRules:
	// Suffix correction: end 'и' after vowel -> 'й'; 'ии' -> 'ий'
	return applySuffixRules(cyr)
}

// applySuffixRules applies to every converted word (bigram, unigram, or fallback).
func applySuffixRules(cyr string) string {
	// 1. 'ии' -> 'ий' (суулийн -> сүүлийн)
	cyr = strings.ReplaceAll(cyr, "ии", "ий")
	// 2. End-of-word 'и' after vowel -> 'й' (баиз -> байз)
	runes := []rune(cyr)
	if len(runes) > 1 && runes[len(runes)-1] == 'и' && isCyrillicVowel(runes[len(runes)-2]) {
		cyr = string(runes[:len(runes)-1]) + "й"
	}
	return cyr
}

// fixSlang fixes common Mongolian shorthand after conversion (залхуу бичиглэл).
// Call after conversion, before joining words.
func fixSlang(cyrWord, prevCyrWord string) string {
	switch cyrWord {
	case "н":
		return "нь" // 'гарах н' -> 'гарах нь'
	case "ю":
		return "юу" // 'ю' -> 'юу'
	case "юн":
		return "юун" // 'юн' -> 'юун'
	case "у", "ү":
		// Standalone particle: өмнөх үгийн эгшигний нийлэлтөөр уу эсвэл үү
		if hasCyrillicFrontVowel(prevCyrWord) {
			return "үү"
		}
		return "уу"
	}
	return cyrWord
}

// hasCyrillicFrontVowel returns true if word contains ө, ү, э, е (өмнө талын эгшиг).
func hasCyrillicFrontVowel(cyr string) bool {
	for _, r := range cyr {
		switch r {
		case 'ө', 'ү', 'э', 'е':
			return true
		}
	}
	return false
}

// isCyrillicVowel returns true for а, е, ё, и, о, ө, у, ү, э.
func isCyrillicVowel(r rune) bool {
	switch r {
	case 'а', 'е', 'ё', 'и', 'о', 'ө', 'у', 'ү', 'э':
		return true
	}
	return false
}

// fallbackWithIRules: character-by-character; ii->ий; i at end after vowel -> й.
func (e *Engine) fallbackWithIRules(latin string) string {
	runes := []rune(latin)
	var res strings.Builder
	var lastCyr rune
	for idx := 0; idx < len(runes); idx++ {
		// Try 2-char first (ii -> ий, sh, ch, ...)
		if idx+1 < len(runes) {
			two := string(runes[idx : idx+2])
			if c, ok := e.fallback[two]; ok {
				res.WriteString(c)
				if len(c) > 0 {
					lastCyr = []rune(c)[len([]rune(c))-1]
				}
				idx++
				continue
			}
		}
		// Single char
		s := string(runes[idx])
		c, ok := e.fallback[s]
		if !ok {
			res.WriteRune(runes[idx])
			lastCyr = runes[idx]
			continue
		}
		// i at very end of word AND previous Cyrillic is vowel -> й (sain -> сайн)
		if s == "i" && idx == len(runes)-1 && isCyrillicVowel(lastCyr) {
			c = "й"
		}
		res.WriteString(c)
		if len(c) > 0 {
			lastCyr = []rune(c)[len([]rune(c))-1]
		}
	}
	return fixFinalIAndII(res.String())
}

// fixFinalIAndII applies final linguistic rules to Cyrillic fallback output:
//
//  - Double 'i' rule: if the word contains 'ии', convert to 'ий' (e.g. суулийн -> сүүлийн).
//  - End-of-word 'i' rule: if the converted word ends with 'и' and the character before it is a Cyrillic vowel (а,е,ё,и,о,ө,у,ү,э), change that final 'и' to 'й' (e.g. баиз -> байз).
//  - Vowel+'и' in the middle: аи->ай, эи->эй, etc.
func fixFinalIAndII(cyr string) string {
	cyr = strings.ReplaceAll(cyr, "ии", "ий")
	for _, v := range []string{"аи", "эи", "еи", "ёи", "ои", "уи", "үи"} {
		cyr = strings.ReplaceAll(cyr, v, string([]rune(v)[0])+"й")
	}
	runes := []rune(cyr)
	if len(runes) < 2 {
		return cyr
	}
	last := runes[len(runes)-1]
	prev := runes[len(runes)-2]
	if last == 'и' && isCyrillicVowel(prev) {
		runes[len(runes)-1] = 'й'
		return string(runes)
	}
	return cyr
}

// applyCase applies the case pattern of src to dst (e.g. "Sain" -> "Сайн"). Called after word is converted.
func applyCase(src, dst string) string {
	srcR := []rune(src)
	dstR := []rune(dst)
	if len(dstR) == 0 {
		return dst
	}
	allUpper := true
	for _, r := range srcR {
		if unicode.IsLetter(r) && !unicode.IsUpper(r) {
			allUpper = false
			break
		}
	}
	if allUpper && len(srcR) > 0 && unicode.IsUpper(srcR[0]) {
		out := make([]rune, len(dstR))
		for j, r := range dstR {
			if j == 0 {
				out[j] = unicode.ToUpper(r)
			} else {
				out[j] = unicode.ToLower(r)
			}
		}
		return string(out)
	}
	if len(srcR) > 0 && unicode.IsUpper(srcR[0]) {
		out := make([]rune, len(dstR))
		out[0] = unicode.ToUpper(dstR[0])
		for j := 1; j < len(dstR); j++ {
			out[j] = unicode.ToLower(dstR[j])
		}
		return string(out)
	}
	return dst
}
