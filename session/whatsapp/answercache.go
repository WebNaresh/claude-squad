package whatsapp

// Answer cache: when Sonnet answers an ANSWER-type question from the
// playbook, save the Q→A pair. Next time a similar question comes for the
// same project, return the cached answer without calling Sonnet (user,
// 2026-12-17: "usage is going very fast").
//
// Only ANSWER is cached (factual how-to from playbook). DRAFT, WORK, CALL
// and NONE depend on context (money, bugs, account data) and are never
// cached. The cache is per-project because each project has its own
// playbook.
//
// Matching: normalize both questions (lowercase, strip punctuation, collapse
// whitespace), extract words, compare as sets. If the word-overlap score is
// above the threshold, it's a hit. This catches "how to file GST return"
// matching "GST return kaise file kare" without needing Ollama.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// cacheEntry: one cached ANSWER.
type cacheEntry struct {
	Question   string    `json:"q"`
	Words      []string  `json:"words"`
	Reply      string    `json:"reply"`
	Kind       string    `json:"kind"`
	Hash       string    `json:"hash"`
	At         time.Time `json:"at"`
	Hits       int       `json:"hits"`
	LastHit    time.Time `json:"last_hit,omitempty"`
	Project    string    `json:"project"`
	ChatName   string    `json:"chat,omitempty"`
	FromSonnet bool      `json:"from_sonnet"`
}

// cacheFile: the on-disk format, including the playbook hash for
// invalidation when the playbook changes.
type cacheFile struct {
	PlaybookHash string       `json:"playbook_hash"`
	Entries      []cacheEntry `json:"entries"`
}

const (
	cacheTTL      = 7 * 24 * time.Hour // answers expire after 7 days
	cacheMaxSize  = 200                 // per-project entries
	cacheMinWords = 3                   // questions shorter than this aren't cached
	cacheMinScore = 0.65                // word overlap threshold for a cache hit
)

var cacheMu sync.Mutex

var answerCachePath = func(project string) string {
	h := sha256.Sum256([]byte(project))
	name := "answercache_" + hex.EncodeToString(h[:8]) + ".json"
	return filepath.Join(Dir(), name)
}

// playbookHash returns a hash of the project's support playbook file.
func playbookHash(project string) string {
	b, err := os.ReadFile(playbookPath(project))
	if err != nil {
		return ""
	}
	// cs rewrites the pitch numbers every week: that made every learned
	// answer stale (2026-12-26). They say nothing about how to do things.
	return hashText(strings.SplitN(string(b), "\n## Pitch results", 2)[0])
}

func hashText(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:16])
}

// readCache loads the cache for a project. If the playbook changed since
// the cache was written, the cache is stale and returns empty.
func readCache(project string) []cacheEntry {
	var cf cacheFile
	_ = readJSON(answerCachePath(project), &cf)
	if cf.PlaybookHash != "" && cf.PlaybookHash != playbookHash(project) && cf.PlaybookHash != wholePlaybookHash(project) {
		feed("   answer cache invalidated: playbook changed")
		return nil
	}
	return cf.Entries
}

// wholePlaybookHash is how caches were marked before 2026-12-26.
func wholePlaybookHash(project string) string {
	b, _ := os.ReadFile(playbookPath(project))
	return hashText(string(b))
}

// linkRe finds links in a reply.
var linkRe = regexp.MustCompile(`https?://[^\s)>\]]+`)

// playbookLinks: every link in the reply is written in the playbook, so it
// is a guide or video for everyone, not one customer's.
func playbookLinks(project, reply string) bool {
	pb := playbookText(project)
	for _, l := range linkRe.FindAllString(reply, -1) {
		if !strings.Contains(pb, strings.TrimRight(l, ".,;:!?")) {
			return false
		}
	}
	return true
}

// writeCache saves the cache for a project, including the current
// playbook hash so changes invalidate it.
func writeCache(project string, entries []cacheEntry) {
	cf := cacheFile{
		PlaybookHash: playbookHash(project),
		Entries:      entries,
	}
	b, _ := json.MarshalIndent(cf, "", "  ")
	_ = os.WriteFile(answerCachePath(project), b, 0644)
}

// ClearCache removes all cached answers for a project.
func ClearCache(project string) int {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	entries := readCache(project)
	n := len(entries)
	writeCache(project, nil)
	return n
}

// normalizeQuestion: lowercase, strip punctuation, collapse whitespace.
func normalizeQuestion(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// extractWords: unique words from normalized text, sorted.
func extractWords(s string) []string {
	seen := map[string]bool{}
	var words []string
	for _, w := range strings.Fields(normalizeQuestion(s)) {
		if len(w) < 2 {
			continue // skip single letters
		}
		if !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	sort.Strings(words)
	return words
}

// stopWords: common words that don't help matching.
var stopWords = map[string]bool{
	"the": true, "is": true, "in": true, "to": true, "of": true,
	"and": true, "or": true, "for": true, "it": true, "my": true,
	"me": true, "we": true, "do": true, "how": true, "can": true,
	"what": true, "where": true, "when": true, "why": true, "which": true,
	"please": true, "sir": true, "mam": true, "madam": true,
	"kya": true, "hai": true, "ko": true, "ka": true, "ki": true,
	"ke": true, "se": true, "pe": true, "par": true, "mein": true,
	"ye": true, "wo": true, "kaise": true, "kab": true, "kahan": true,
}

// contentWords: words minus stop words.
func contentWords(words []string) []string {
	var out []string
	for _, w := range words {
		if !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

// wordOverlap: Jaccard similarity on content words.
func wordOverlap(a, b []string) float64 {
	ca := contentWords(a)
	cb := contentWords(b)
	if len(ca) == 0 || len(cb) == 0 {
		return 0
	}
	set := map[string]bool{}
	for _, w := range ca {
		set[w] = true
	}
	inter := 0
	union := map[string]bool{}
	for _, w := range ca {
		union[w] = true
	}
	for _, w := range cb {
		union[w] = true
		if set[w] {
			inter++
		}
	}
	return float64(inter) / float64(len(union))
}

// questionHash: stable hash for exact dedup.
func questionHash(normalized string) string {
	h := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(h[:12])
}

// CacheLookup checks the answer cache for a matching question. Returns the
// cached reply and kind, or "" if no match. Only returns ANSWER entries.
func CacheLookup(project, message string) (reply, kind string) {
	// strip reply-to prefix for matching
	text := message
	if strings.HasPrefix(text, "(replying to:") {
		if i := strings.Index(text, ")\n"); i >= 0 {
			text = strings.TrimSpace(text[i+2:])
		}
	}
	norm := normalizeQuestion(text)
	words := extractWords(text)
	if len(contentWords(words)) < cacheMinWords {
		return "", ""
	}
	hash := questionHash(norm)

	cacheMu.Lock()
	defer cacheMu.Unlock()

	entries := readCache(project)
	now := time.Now()
	bestScore := 0.0
	bestIdx := -1
	taught := lastTaught(project)

	for i, e := range entries {
		if now.Sub(e.At) > cacheTTL {
			continue
		}
		if e.Kind != "ANSWER" || e.At.Before(taught) { // may break a newer rule
			continue
		}
		// exact match: same normalized question
		if e.Hash == hash {
			entries[i].Hits++
			entries[i].LastHit = now
			writeCache(project, entries)
			return e.Reply, e.Kind
		}
		// fuzzy match: word overlap
		score := wordOverlap(words, e.Words)
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx >= 0 && bestScore >= cacheMinScore {
		entries[bestIdx].Hits++
		entries[bestIdx].LastHit = now
		writeCache(project, entries)
		return entries[bestIdx].Reply, entries[bestIdx].Kind
	}
	return "", ""
}

// unsafeCacheRe: replies with customer-specific data are not cached
// (cross-user leak: a reply mentioning one customer's name, amount or
// phone number must not be served to another customer's question).
var unsafeCacheRe = regexp.MustCompile(
	`(?i)` +
		`\d{10,}` + // phone numbers
		`|₹\s*[\d,]+` + // amounts
		`|rs\.?\s*[\d,]+` + // amounts
		`|@[a-zA-Z]`, // @mentions
)

// CacheSave stores an ANSWER in the cache for future reuse. fromSonnet
// marks entries that came from Sonnet (used by SonnetExamples to avoid
// feeding Ollama's own answers back as "good examples").
func CacheSave(project, message, reply, kind string, fromSonnet bool) {
	if kind != "ANSWER" || strings.TrimSpace(reply) == "" || promptTalk(reply) {
		return
	}
	if unsafeCacheRe.MatchString(linkRe.ReplaceAllString(reply, "")) || !playbookLinks(project, reply) {
		return
	}
	text := message
	if strings.HasPrefix(text, "(replying to:") {
		if i := strings.Index(text, ")\n"); i >= 0 {
			text = strings.TrimSpace(text[i+2:])
		}
	}
	norm := normalizeQuestion(text)
	words := extractWords(text)
	if len(contentWords(words)) < cacheMinWords {
		return
	}
	hash := questionHash(norm)

	cacheMu.Lock()
	defer cacheMu.Unlock()

	entries := readCache(project)
	now := time.Now()

	// dedup: replace existing entry with same hash
	for i, e := range entries {
		if e.Hash == hash {
			entries[i].Reply = reply
			entries[i].At = now
			entries[i].FromSonnet = fromSonnet
			writeCache(project, entries)
			return
		}
	}

	// evict expired and over-limit
	var live []cacheEntry
	for _, e := range entries {
		if now.Sub(e.At) <= cacheTTL {
			live = append(live, e)
		}
	}
	if len(live) >= cacheMaxSize {
		// drop least-hit entry
		sort.Slice(live, func(i, j int) bool { return live[i].Hits < live[j].Hits })
		live = live[1:]
	}

	live = append(live, cacheEntry{
		Question:   text,
		Words:      words,
		Reply:      reply,
		Kind:       kind,
		Hash:       hash,
		At:         now,
		Project:    filepath.Base(project),
		FromSonnet: fromSonnet,
	})
	writeCache(project, live)
	feed("   💾 cached answer for future reuse (%d entries)", len(live))
}

// SonnetExamples returns up to n Sonnet ANSWER entries from the cache, the
// ones most like the question first, then the newest, formatted as few-shot
// examples for the free model. It learns the tone, format and navigation
// paths Sonnet uses.
func SonnetExamples(project, question string, n int) string {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	entries := readCache(project)
	now := time.Now()

	// collect live Sonnet ANSWER entries, newest first
	var examples []cacheEntry
	for _, e := range entries {
		if now.Sub(e.At) > cacheTTL || !e.FromSonnet || e.Kind != "ANSWER" {
			continue
		}
		examples = append(examples, e)
	}
	words := extractWords(question)
	sort.Slice(examples, func(i, j int) bool {
		a, b := wordOverlap(words, examples[i].Words), wordOverlap(words, examples[j].Words)
		if a != b {
			return a > b
		}
		return examples[i].At.After(examples[j].At)
	})
	if len(examples) > n {
		examples = examples[:n]
	}
	if len(examples) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("Examples of good replies (learn the tone and format):\n")
	for i, e := range examples {
		q := e.Question
		if len(q) > 100 {
			q = q[:100] + "..."
		}
		b.WriteString(fmt.Sprintf("\nExample %d:\nCustomer: %s\nANSWER\nREPLY: %s\n", i+1, q, e.Reply))
	}
	return b.String()
}

// CacheStats returns a one-line summary of a project's answer cache.
func CacheStats(project string) string {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	entries := readCache(project)
	now := time.Now()
	live, totalHits := 0, 0
	for _, e := range entries {
		if now.Sub(e.At) <= cacheTTL {
			live++
			totalHits += e.Hits
		}
	}
	return fmt.Sprintf("%d cached answers, %d total hits", live, totalHits)
}

// CacheForget removes the saved answer to message, and any with this reply:
// you deleted or changed it, so it must not be given again.
func CacheForget(project, message, reply string) {
	if i := strings.Index(message, ")\n"); i >= 0 && strings.HasPrefix(message, "(replying to:") {
		message = strings.TrimSpace(message[i+2:])
	}
	hash := questionHash(normalizeQuestion(message))
	cacheMu.Lock()
	defer cacheMu.Unlock()
	all := readCache(project)
	keep := all[:0:0]
	for _, e := range all {
		if e.Hash != hash && strings.TrimSpace(e.Reply) != strings.TrimSpace(reply) {
			keep = append(keep, e)
		}
	}
	if len(keep) < len(all) {
		writeCache(project, keep)
	}
}
