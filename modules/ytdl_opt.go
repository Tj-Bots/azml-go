package modules

import (
	"encoding/json"
	"fmt"
	"strings"
)

// splitYtOpt takes the "-opt {json}" part out of a command text (the JSON has spaces and quotes,
// so it is cut by its braces before the text is split into words). Python style True/False/None work.
func splitYtOpt(text string) (rest, optJSON string) {
	idx := -1
	for _, sep := range []string{" -opt ", "\n-opt ", " -opt\n"} {
		if i := strings.Index(text, sep); i >= 0 {
			idx = i + 1
			break
		}
	}
	if idx < 0 {
		return text, ""
	}
	after := strings.TrimLeft(text[idx+len("-opt"):], " \t\n")
	if !strings.HasPrefix(after, "{") {
		return text, ""
	}
	depth, inStr, esc := 0, byte(0), false
	end := -1
loop:
	for i := 0; i < len(after); i++ {
		c := after[i]
		switch {
		case inStr != 0:
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == inStr {
				inStr = 0
			}
		case c == '"' || c == '\'':
			inStr = c
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				end = i + 1
				break loop
			}
		}
	}
	if end < 0 {
		return text, ""
	}
	return strings.TrimSpace(text[:idx]) + " " + after[end:], after[:end]
}

// pyToJSON: True/False/None outside strings -> true/false/null, 'x' strings -> "x".
func pyToJSON(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		if c == '"' || c == '\'' {
			q := c
			j := i + 1
			var str strings.Builder
			for j < len(s) && s[j] != q {
				if s[j] == '\\' && j+1 < len(s) {
					str.WriteByte(s[j])
					j++
				} else if s[j] == '"' {
					str.WriteByte('\\')
				}
				str.WriteByte(s[j])
				j++
			}
			b.WriteString(`"` + str.String() + `"`)
			i = j + 1
			continue
		}
		matched := false
		for _, kv := range [][2]string{{"True", "true"}, {"False", "false"}, {"None", "null"}} {
			if strings.HasPrefix(s[i:], kv[0]) {
				b.WriteString(kv[1])
				i += len(kv[0])
				matched = true
				break
			}
		}
		if !matched {
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// ytOptArgs turns a yt-dlp options dict (as the Python bots take it) into yt-dlp command line
// options; only known keys are used, anything else is ignored.
func ytOptArgs(optJSON string) (format string, args []string, err error) {
	var o map[string]any
	if err = json.Unmarshal([]byte(pyToJSON(optJSON)), &o); err != nil {
		return "", nil, fmt.Errorf("invalid -opt: %v", err)
	}
	on := func(k string) bool { v, _ := o[k].(bool); return v }
	str := func(k string) string { v, _ := o[k].(string); return v }
	if f := str("format"); f != "" {
		format = f
	}
	if on("writethumbnail") {
		args = append(args, "--write-thumbnail")
	}
	if on("writesubtitles") {
		args = append(args, "--write-subs")
	}
	if on("writeautomaticsub") {
		args = append(args, "--write-auto-subs")
	}
	if l, ok := o["subtitleslangs"].([]any); ok && len(l) > 0 {
		var langs []string
		for _, x := range l {
			if s, ok := x.(string); ok && s != "" {
				langs = append(langs, s)
			}
		}
		if len(langs) > 0 {
			args = append(args, "--sub-langs", strings.Join(langs, ","))
		}
	}
	if on("noplaylist") {
		args = append(args, "--no-playlist")
	}
	if s := str("merge_output_format"); s != "" {
		args = append(args, "--merge-output-format", s)
	}
	if s := str("playlist_items"); s != "" {
		args = append(args, "--playlist-items", s)
	}
	if pps, ok := o["postprocessors"].([]any); ok {
		for _, p := range pps {
			pp, _ := p.(map[string]any)
			switch pp["key"] {
			case "FFmpegMetadata":
				args = append(args, "--embed-metadata")
			case "EmbedThumbnail":
				args = append(args, "--embed-thumbnail")
			case "FFmpegEmbedSubtitle":
				args = append(args, "--embed-subs")
			case "FFmpegExtractAudio":
				args = append(args, "-x")
				if c, _ := pp["preferredcodec"].(string); c != "" {
					args = append(args, "--audio-format", c)
				}
				switch q := pp["preferredquality"].(type) {
				case string:
					if q != "" {
						args = append(args, "--audio-quality", q)
					}
				case float64:
					args = append(args, "--audio-quality", fmt.Sprintf("%g", q))
				}
			}
		}
	}
	return format, args, nil
}
