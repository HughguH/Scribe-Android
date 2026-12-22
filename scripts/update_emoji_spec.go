package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

type EmojiEntry struct {
	Emoji   string
	Version string
	Name    string
}

func downloadUnicode(url string) (string, error) {
	resp, err := http.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("wrong response status: %d ", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func normalizeEmoji(emoji string) string {
	return strings.ReplaceAll(emoji, "\uFE0F", "")
}
func loadExistingEmoji(path string) (map[string]struct{}, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	have := make(map[string]struct{})

	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}

		if !strings.Contains(line, ";;") {
			continue
		}

		emoji := strings.Split(line, ";;")[0]
		emoji = normalizeEmoji(emoji)

		have[emoji] = struct{}{}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return have, nil
}

func parseUnicode(text string) []EmojiEntry {
	var entries []EmojiEntry
	re := regexp.MustCompile(`^[0-9A-F ]+;\s*fully-qualified\s+#\s+(\S+)\s+(E[\d.]+)\s+(.*)$`)
	lines := strings.Split(text, "\n")

	for _, line := range lines {
		matches := re.FindStringSubmatch(line)

		if matches == nil {
			continue
		}
		entry := EmojiEntry{
			Emoji:   matches[1],
			Version: matches[2],
			Name:    matches[3],
		}
		entries = append(entries, entry)
	}
	return entries
}

var groups = map[string]string{
	"Smileys & Emotion": "smileys_emotion",
	"People & Body":     "people_body",
	"Animals & Nature":  "animals_nature",
	"Food & Drink":      "food_drink",
	"Travel & Places":   "travel_places",
	"Activities":        "activities",
	"Objects":           "objects",
	"Symbols":           "symbols",
	"Flags":             "flags",
}

var (
	groupRe = regexp.MustCompile(`^# group: (.*)$`)
	emojiRe = regexp.MustCompile(`^[0-9A-F ]+;\s*fully-qualified\s+#\s+(\S+)\s+(E[\d.]+)\s+(.*)$`)
	skinRe  = regexp.MustCompile(`[\x{1F3FB}-\x{1F3FF}]`)
)

type Entry struct {
	Emoji    string
	Variants []string
}

func findMissing(text string, existing map[string]struct{}) map[string][]*Entry {
	missing := make(map[string][]*Entry)
	index := make(map[string]*Entry) // emoji bazowe -> wpis, do doklejania wariantów
	category := ""

	for _, line := range strings.Split(text, "\n") {
		if m := groupRe.FindStringSubmatch(line); m != nil {
			category = groups[m[1]] // pusty string dla grup, których Scribe nie używa
			continue
		}
		m := emojiRe.FindStringSubmatch(line)
		if m == nil || category == "" {
			continue
		}

		emoji := m[1]
		base := normalizeEmoji(skinRe.ReplaceAllString(emoji, ""))
		if _, ok := existing[base]; ok {
			continue
		}

		if skinRe.MatchString(emoji) { // wariant koloru skóry
			if e, ok := index[base]; ok {
				e.Variants = append(e.Variants, emoji)
			}
			continue
		}

		e := &Entry{Emoji: emoji}
		index[base] = e
		missing[category] = append(missing[category], e)
	}
	return missing
}

func insertMissing(path string, missing map[string][]*Entry) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")

	var out []string
	section := ""
	lastIdx := -1 // miejsce tuż za ostatnią niepustą linią bieżącej sekcji
	added := 0

	flush := func() {
		entries, ok := missing[section]
		if !ok || lastIdx < 0 {
			return
		}
		var newLines []string
		for _, e := range entries {
			newLines = append(newLines, e.Emoji+";;")
			for _, v := range e.Variants {
				newLines = append(newLines, "\t"+v+";;")
			}
			added++
		}
		tail := append([]string{}, out[lastIdx:]...)
		out = append(out[:lastIdx], newLines...)
		out = append(out, tail...)
		delete(missing, section)
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "[") {
			flush() // zamknij poprzednią sekcję
			section = strings.Trim(strings.TrimSpace(line), "[]")
			out = append(out, line)
			lastIdx = len(out)
			continue
		}
		out = append(out, line)
		if section != "" && strings.TrimSpace(line) != "" {
			lastIdx = len(out)
		}
	}
	flush()

	if len(missing) > 0 {
		return 0, fmt.Errorf("sections not found in file: %v", missing)
	}
	if added == 0 {
		return 0, nil
	}
	err = os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
	return added, err
}

func main() {
	if len(os.Args) < 3 {
		fmt.Println("usage: go run update_emoji_spec.go <emoji-test.txt URL> <emoji_spec.txt>")
		os.Exit(1)
	}
	url, specPath := os.Args[1], os.Args[2]

	text, err := downloadUnicode(url)
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
	existing, err := loadExistingEmoji(specPath)
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}

	missing := findMissing(text, existing)
	if len(missing) == 0 {
		fmt.Println("No missing emojis.")
		return
	}
	added, err := insertMissing(specPath, missing)
	if err != nil {
		fmt.Println("Error:", err)
		os.Exit(1)
	}
	fmt.Printf("Added %d emojis.\n", added)
}
