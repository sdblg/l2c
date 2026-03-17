package converter

import (
	"context"
	"encoding/csv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Engine performs Latin to Cyrillic conversion using a bigram model and conservative fallback.
type Engine struct {
	BigramData       map[string]map[string]string
	fallback         map[string]string
	dataDir          string   // for worker and ReloadModel
	unrecognizedPath string   // path to log words that used fallback
	unrecognizedLogMu sync.Mutex
	bigramMu         sync.RWMutex // guards BigramData for thread-safe hot-reload (ReloadModel)
}

// NewEngine loads the bigram model from dataDir/bigram_data.csv.
// CSV format: prev_latin, current_latin, best_cyrillic [, weight]
func NewEngine(dataDir string) (*Engine, error) {
	bigram, err := loadBigram(filepath.Join(dataDir, "bigram_data.csv"))
	if err != nil {
		return nil, err
	}
	return &Engine{
		BigramData:       bigram,
		fallback:         conservativeFallback(),
		dataDir:          dataDir,
		unrecognizedPath: filepath.Join(dataDir, "unrecognized_words.txt"),
	}, nil
}

func loadBigram(path string) (map[string]map[string]string, error) {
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
	return bigram, nil
}

func conservativeFallback() map[string]string {
	return map[string]string{
		"a": "а", "b": "б", "v": "в", "g": "г", "d": "д",
		"e": "э", "z": "з", "j": "ж", "i": "и", "k": "к", "l": "л",
		"m": "м", "n": "н", "o": "о", "p": "п", "r": "р",
		"s": "с", "t": "т", "u": "у", "f": "ф", "h": "х",
		"y": "и",
		"ii": "ий", // suuliin -> сүүлийн
		"sh": "ш", "ch": "ч", "ts": "ц", "zh": "ж",
		"yu": "ю", "ya": "я",
	}
}

// Convert converts Latin text to Cyrillic. Tokenizes by words (letters only); all other
// runes (spaces, newlines, tabs, digits, punctuation) are preserved 1:1. Only alphabetic
// tokens are passed to conversion.
func (e *Engine) Convert(input string) string {
	var out strings.Builder
	runes := []rune(input)
	prevLat := "null"
	prevCyr := ""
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
//  1. Hardcoded overrides (uvur, uuriin, uul)
//  2. Bigram(prev + current)
//  3. Unigram: BigramData["null"][latin]
//  4. Unigram: current under any prev
//  5. Character-by-character fallback, then suffix rules, then vowel harmony
func (e *Engine) convertWord(latin, prevLat string) string {
	e.bigramMu.RLock()
	defer e.bigramMu.RUnlock()
	var cyr string
	// 0. Hardcoded overrides for very common words (эгшиг зохицох)
	if c, ok := vowelHarmonyOverrides[latin]; ok {
		return c
	}
	// 1. Bigram (prev + current)
	if m, ok := e.BigramData[prevLat]; ok {
		if c, found := m[latin]; found {
			cyr = c
			goto applyRules
		}
	}
	// 2. Unigram: standalone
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
	// 4. Character-by-character fallback — log for later training
	e.logUnrecognized(latin)
	cyr = e.fallbackWithIRules(latin)
applyRules:
	cyr = applySuffixRules(cyr)
	cyr = applyVowelHarmony(cyr)
	cyr = applyEeVowelHarmony(cyr)
	cyr = applyLoanWordCorrections(cyr)
	cyr = applyFrontVowelYaEnding(cyr)
	cyr = applyNormalizeGrammar(cyr)
	cyr = applyJuJueHarmony(cyr)
	cyr = applyGuiSuffix(cyr)
	return cyr
}

// logUnrecognized appends the latin word to unrecognized_words.txt when fallback was used.
// Safe for concurrent use; use for collecting new slang/words to add to the model.
func (e *Engine) logUnrecognized(latin string) {
	if latin == "" || e.unrecognizedPath == "" {
		return
	}
	e.unrecognizedLogMu.Lock()
	defer e.unrecognizedLogMu.Unlock()
	f, err := os.OpenFile(e.unrecognizedPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return // best-effort; don't fail conversion
	}
	defer f.Close()
	f.WriteString(latin + "\n")
}

// ReloadModel re-reads bigram_data.csv and replaces the in-memory model (no restart).
func (e *Engine) ReloadModel() error {
	e.bigramMu.Lock()
	defer e.bigramMu.Unlock()
	bigram, err := loadBigram(filepath.Join(e.dataDir, "bigram_data.csv"))
	if err != nil {
		return err
	}
	e.BigramData = bigram
	return nil
}

const minCountForPromotion = 3

// StartBackgroundWorker runs daily at 03:00 AM: promote frequent unrecognized words to
// raw_corpus (if not already present), run prepare_data.py, then ReloadModel().
// Uses bigramMu (sync.RWMutex) for thread-safe hot-reload.
func (e *Engine) StartBackgroundWorker(ctx context.Context) {
	go func() {
		for {
			next := nextRunAt03()
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(next)):
				e.runPromotionWorker()
			}
		}
	}()
}

// nextRunAt03 returns the next 03:00 AM (local time).
func nextRunAt03() time.Time {
	now := time.Now()
	next := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

func (e *Engine) runPromotionWorker() {
	// 1. Read and count unrecognized_words.txt
	path := filepath.Join(e.dataDir, "unrecognized_words.txt")
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	var words []string
	for _, line := range lines {
		w := strings.TrimSpace(strings.ToLower(line))
		if w != "" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return
	}
	counts := make(map[string]int)
	for _, w := range words {
		counts[w]++
	}

	repoRoot := filepath.Dir(e.dataDir)
	rawPath := filepath.Join(repoRoot, "raw_corpus.txt")

	// 2. Load existing raw_corpus lines (append only if not already present)
	existing := make(map[string]bool)
	if rawData, err := os.ReadFile(rawPath); err == nil {
		for _, line := range strings.Split(string(rawData), "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				existing[line] = true
			}
		}
	}

	// 3. Words with frequency > 3: convert to Cyrillic, append only if not in raw_corpus
	var toAppend []string
	for lat, count := range counts {
		if count <= minCountForPromotion {
			continue
		}
		cyr := e.convertWord(lat, "null")
		if cyr == "" || existing[cyr] {
			continue
		}
		existing[cyr] = true
		toAppend = append(toAppend, cyr)
	}
	if len(toAppend) > 0 {
		f, err := os.OpenFile(rawPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err == nil {
			for _, cyr := range toAppend {
				f.WriteString(cyr + "\n")
			}
			f.Close()
		}
	}

	// 4. Run prepare_data.py (repo root)
	scriptPath := filepath.Join(repoRoot, "scripts", "prepare_data.py")
	if _, err := os.Stat(scriptPath); err != nil {
		return
	}
	cmd := exec.Command("python3", scriptPath)
	cmd.Dir = repoRoot
	if err := cmd.Run(); err != nil {
		return
	}

	// 5. Hot-reload; bigramMu (sync.RWMutex) prevents race conditions during ReloadModel
	if err := e.ReloadModel(); err != nil {
		return
	}
	// 6. Clear unrecognized_words.txt after successful run to start fresh
	_ = os.WriteFile(path, nil, 0644)
}

// vowelHarmonyOverrides: түгээмэл үгсийн тодорхой хөрвүүлэлт (u->у гэхээс илүү).
var vowelHarmonyOverrides = map[string]string{
	"uvur":   "өвөр",
	"uuriin": "үүрийн",
	"uul":    "уул",
	"oo":     "өө",   // Double O -> өө (Oo -> Өө via applyCase)
	"zaza":   "заза",
	"alaad":  "алаад",
	"hayasan": "хаясан",
	"bga":    "байгаа юм",
	"bgan":   "байгаа юм",
	"bishu":  "биш үү",
	"bishuu": "биш үү",
	"chin":   "чинь",
	"ve":     "вэ",
	"be":     "вэ",
	"we":     "вэ",
	"ymar":   "ямар",
	"yavdal": "явдал",
	"hugatsaani": "хугацааны",
	"huushuur": "хушуур",
	"eruusuu": "ерөөсөө",
	"gariu": "хариу",
	"email": "имэйл",
	"msg": "мессеж",
	"ugduggui": "өгдөггүй",
	"shuu": "шүү",
	"shu": "шүү",
	"sariin": "сарын",
	"eruus": "ерөөс",
	"hi": "хай",
	"all": "бүгдээрээ",
	"ok": "ок",
	"thanks": "баярлалаа",
}

// loanWordCorrections: гадаад үгсийн засвар (тэ->те, е-гээр бичих).
var loanWordCorrections = map[string]string{
	"тэст":    "тест",
	"програм": "программ",
	"сэрвэр":  "сервер",
	"хуушуур": "хушуур",
	"эрүүс": "ерөөс",
}

// applyVowelHarmony: эгшиг зохицох — эхний У/у-г ө/ү болгох (өмнө талын эгшигтэй үг).
func applyVowelHarmony(cyr string) string {
	runes := []rune(cyr)
	if len(runes) == 0 {
		return cyr
	}
	rest := string(runes[1:])
	hasOe := strings.ContainsRune(rest, 'ө')
	hasUe := strings.ContainsRune(rest, 'ү') || strings.ContainsRune(rest, 'е') || strings.ContainsRune(rest, 'и') || strings.ContainsRune(rest, 'э')
	// Эхний "уу" -> "үү" (үүрийн г.м)
	if len(runes) >= 2 && runes[0] == 'у' && runes[1] == 'у' && (hasOe || hasUe) {
		runes[0], runes[1] = 'ү', 'ү'
		return string(runes)
	}
	// Эхний "у" -> "ө" эсвэл "ү"
	if runes[0] == 'у' {
		if hasOe {
			runes[0] = 'ө'
			return string(runes)
		}
		if hasUe {
			runes[0] = 'ү'
			return string(runes)
		}
	}
	return cyr
}

// applyEeVowelHarmony: үг дотор 'э' байвал у->ү, о->ө (өмнө талын эгшиг доминал). E.g. түрүүслэх.
func applyEeVowelHarmony(cyr string) string {
	if !strings.ContainsRune(cyr, 'э') {
		return cyr
	}
	cyr = strings.ReplaceAll(cyr, "у", "ү")
	cyr = strings.ReplaceAll(cyr, "о", "ө")
	return cyr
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

// applyLoanWordCorrections: гадаад үг — тэ->те г.м (тест, программ, сервер).
func applyLoanWordCorrections(cyr string) string {
	if corrected, ok := loanWordCorrections[cyr]; ok {
		return corrected
	}
	return cyr
}

// applyFrontVowelYaEnding: өмнө талын эгшигтэй үг төгсгөлд нь "я" бол "яа" (эмэгтэй нэр г.м).
func applyFrontVowelYaEnding(cyr string) string {
	runes := []rune(cyr)
	if len(runes) == 0 {
		return cyr
	}
	if runes[len(runes)-1] != 'я' {
		return cyr
	}
	if !hasCyrillicFrontVowel(cyr) {
		return cyr
	}
	return cyr + "а"
}

// applyNormalizeGrammar: зөв бичиг (ь дүрэм, эзэмших -ны/-ний зөв эгшиг).
// Таних гэх мэт үгийн и→ь (таньдаг, таньж, таньх); хониний→хонины (ар талын эгшигт хонь).
func applyNormalizeGrammar(cyr string) string {
	cyr = strings.ReplaceAll(cyr, "танидаг", "таньдаг")
	cyr = strings.ReplaceAll(cyr, "таниж", "таньж")
	cyr = strings.ReplaceAll(cyr, "таних", "таньх")
	cyr = strings.ReplaceAll(cyr, "хониний", "хонины")
	return cyr
}

// applyJuJueHarmony: ж+у эгшиг зохицох — өмнө талын эгшигтэй үгт "жу" -> "жү" (geju -> гэжү).
func applyJuJueHarmony(cyr string) string {
	if hasCyrillicFrontVowel(cyr) {
		cyr = strings.ReplaceAll(cyr, "жу", "жү")
	}
	return cyr
}

// applyGuiSuffix: тэмдэг нэр -гүй зөв эгшиг — төгсгөлийн "гуй" -> "гүй" (алдаагуй -> алдаагүй).
func applyGuiSuffix(cyr string) string {
	runes := []rune(cyr)
	if len(runes) >= 3 {
		suffix := string(runes[len(runes)-3:])
		if suffix == "гуй" {
			runes[len(runes)-2] = 'ү'
			return string(runes)
		}
	}
	return cyr
}

// fixSlang fixes common Mongolian shorthand after conversion (залхуу бичиглэл).
// Call after conversion, before joining words.
func fixSlang(cyrWord, prevCyrWord string) string {
	// Shorthand splitting: хнээ/хнэ at end -> "х нь ээ" / "х нь э" (үхэхнээ -> үхэх нь ээ)
	runes := []rune(cyrWord)
	if len(runes) >= 4 {
		suffix := string(runes[len(runes)-4:])
		if suffix == "хнээ" {
			return string(runes[:len(runes)-4]) + "х нь ээ"
		}
	}
	if len(runes) >= 3 {
		suffix := string(runes[len(runes)-3:])
		if suffix == "хнэ" {
			return string(runes[:len(runes)-3]) + "х нь э"
		}
	}
	// Question particles: end жү/чу -> "ж үү" / "ч үү" (гэжү -> гэж үү)
	if len(runes) >= 2 {
		suffix := string(runes[len(runes)-2:])
		if suffix == "жү" {
			return string(runes[:len(runes)-2]) + "ж үү"
		}
		if suffix == "чу" {
			return string(runes[:len(runes)-2]) + "ч үү"
		}
	}

	switch cyrWord {
	case "бга", "бган":
		return "байгаа юм" // bga/bgan shorthand
	case "бишу", "бишуу":
		return "биш үү" // bishu/bishuu -> particle separated by space
	case "чин":
		return "чинь" // possessive particle: chin -> чинь (ь)
	case "заза":
		return "заза" // high-priority slang (zaza)
	case "алаад":
		return "алаад" // phrase: alaad hayasan
	case "хаясан":
		return "хаясан" // phrase: alaad hayasan
	case "н":
		return "нь" // 'гарах н' -> 'гарах нь'
	case "бн":
		return "байна" // 'bn' -> 'байна'
	case "бну":
		return "байна уу" // 'бну' -> 'байна уу'
	case "шд":
		return "шүү дээ" // 'shd' -> 'шүү дээ'
	case "шдээ":
		return "шүү дээ" // 'shdee' -> 'шүү дээ'
	case "ю":
		return "юу" // 'ю' -> 'юу'
	case "юн":
		return "юун" // 'юн' -> 'юун'
	case "им":
		return "юм" // 'ym' -> 'юм'
	case "уул":
		return "уул нь" // standalone 'uul' -> 'уул нь'
	case "хониний":
		return "хонины" // хонь = ар талын эгшигт, эзэмших -ны (honinii -> хонины)
	case "у", "ү":
		// Standalone particle: өмнөх үгийн эгшигний нийлэлтөөр уу эсвэл үү
		if hasCyrillicFrontVowel(prevCyrWord) {
			return "үү"
		}
		return "уу"
	case "д":
		// Standalone 'd' -> dative -д (after vowel) or -т (after consonant)
		if prevCyrWord != "" {
			prevRunes := []rune(prevCyrWord)
			if !isCyrillicVowel(prevRunes[len(prevRunes)-1]) {
				return "т"
			}
		}
		return "д"
	case "шуу":
		return "шүү" // prioritize front vowel for emphasis (shuu/shu -> шүү)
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

// applyCase applies the case pattern of src to dst (e.g. "Sain" -> "Сайн", "N" -> "Нь").
// dst may be longer than src (e.g. "n" -> "нь"); case is applied to the full Cyrillic result.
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
