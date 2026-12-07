package ext

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// MetaKinds: the metadata a user can set per kind ("all" is the simple one-value metadata).
var MetaKinds = []string{"global", "video", "audio", "subtitle"}

// HasAdvancedMeta: any of the per-kind templates is set.
func HasAdvancedMeta(m map[string]string) bool {
	for _, k := range MetaKinds {
		if strings.TrimSpace(m[k]) != "" {
			return true
		}
	}
	return false
}

// ParseMetaString: "title=X|artist=Y" (\| for a literal |) as ordered key/value pairs.
func ParseMetaString(s string) [][2]string {
	var out [][2]string
	s = strings.ReplaceAll(s, `\|`, "\x00")
	for _, part := range strings.Split(s, "|") {
		part = strings.ReplaceAll(part, "\x00", "|")
		k, v, ok := strings.Cut(part, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			continue
		}
		out = append(out, [2]string{k, strings.TrimSpace(v)})
	}
	return out
}

// mergeMeta: b's keys over a's, keeping a's order.
func mergeMeta(a, b [][2]string) [][2]string {
	out := append([][2]string{}, a...)
	for _, kv := range b {
		found := false
		for i := range out {
			if strings.EqualFold(out[i][0], kv[0]) {
				out[i][1], found = kv[1], true
			}
		}
		if !found {
			out = append(out, kv)
		}
	}
	return out
}

var metaVarRe = regexp.MustCompile(`\{(\w+)\}`)
var metaYearRe = regexp.MustCompile(`\b(19|20)\d{2}\b`)

// fillMetaVars: the known {vars} get their value (an empty one too), unknown ones stay as written.
func fillMetaVars(s string, vars map[string]string) string {
	s = metaVarRe.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := vars[strings.ToLower(m[1:len(m)-1])]; ok {
			return v
		}
		return m
	})
	// "{audiolang} - @Ch" on a track with no language: no " - " left alone in front
	return strings.Trim(strings.Join(strings.Fields(s), " "), " -|·:")
}

type metaStream struct {
	Index     int               `json:"index"`
	CodecType string            `json:"codec_type"`
	Tags      map[string]string `json:"tags"`
	Disp      map[string]int    `json:"disposition"`
}

func (s metaStream) tag(k string) string {
	for key, v := range s.Tags {
		if strings.EqualFold(key, k) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s metaStream) lang() string {
	if l := s.tag("language"); l != "" && !strings.EqualFold(l, "und") {
		return langName(l)
	}
	return ""
}

func probeMetaStreams(file string) []metaStream {
	out, err := exec.Command(FFprobeBin(), "-v", "error", "-show_entries",
		"stream=index,codec_type:stream_tags:stream_disposition=attached_pic", "-of", "json", file).Output()
	if err != nil {
		return nil
	}
	var pr struct {
		Streams []metaStream `json:"streams"`
	}
	_ = json.Unmarshal(out, &pr)
	return pr.Streams
}

// ApplyMetadata: the per-kind metadata of the user (WZML-X style), plus -meta of the task on top of
// the global one. Every track is copied as is; a track keeps its language unless the user sets one.
//
//	global:   title={basename}|artist=@MyChannel|comment=Encoded by @MyChannel
//	video:    title={basename}
//	audio:    title={audiolang} - @MyChannel      ({audiolang} is the language of that track)
//	subtitle: title={sublang} - @MyChannel        ({sublang} is the language of that track)
//
// Vars: {filename} {basename} {extension} {year} {audiolang} {sublang} ({lang} = the track's language).
func ApplyMetadata(inputFile, outputFile string, m map[string]string, cmdMeta string) error {
	name := filepath.Base(outputFile)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	outExt := strings.ToLower(ext)
	isMP4 := outExt == ".mp4" || outExt == ".m4v" || outExt == ".mov" || outExt == ".m4a"

	streams := probeMetaStreams(inputFile)
	vars := map[string]string{
		"filename": name, "basename": base, "extension": strings.TrimPrefix(ext, "."),
		"year": "", "audiolang": "", "sublang": "", "lang": "",
	}
	if ys := metaYearRe.FindAllString(base, -1); len(ys) > 0 {
		vars["year"] = ys[len(ys)-1]
	}
	for _, s := range streams {
		if s.CodecType == "audio" && vars["audiolang"] == "" {
			vars["audiolang"] = s.lang()
		}
		if s.CodecType == "subtitle" && vars["sublang"] == "" {
			vars["sublang"] = s.lang()
		}
	}

	global := mergeMeta(ParseMetaString(m["global"]), ParseMetaString(cmdMeta))
	perKind := map[string][][2]string{
		"video": ParseMetaString(m["video"]), "audio": ParseMetaString(m["audio"]), "subtitle": ParseMetaString(m["subtitle"]),
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-ignore_unknown", "-i", inputFile}
	if isMP4 {
		args = append(args, "-map", "0:v?", "-map", "0:a?", "-map", "0:s?", "-c", "copy", "-movflags", "+faststart")
	} else {
		args = append(args, "-map", "0", "-c", "copy")
	}
	if len(global) > 0 {
		args = append(args, "-map_metadata:g", "-1") // the old site/encoder junk goes, the user's comes in
	}
	for _, kv := range global {
		k := kv[0]
		if isMP4 && strings.EqualFold(k, "year") {
			k = "date"
		}
		args = append(args, "-metadata", k+"="+fillMetaVars(kv[1], vars))
	}

	short := map[string]string{"video": "v", "audio": "a", "subtitle": "s"}
	count := map[string]int{}
	for _, s := range streams {
		kind := s.CodecType
		sk, ok := short[kind]
		if !ok {
			continue
		}
		i := count[kind]
		count[kind]++
		if kind == "video" && s.Disp["attached_pic"] == 1 {
			continue // the cover keeps its own tags
		}
		tv := map[string]string{}
		for k, v := range vars {
			tv[k] = v
		}
		if kind != "video" {
			tv["lang"] = s.lang()
			if kind == "audio" {
				tv["audiolang"] = tv["lang"]
			} else {
				tv["sublang"] = tv["lang"]
			}
		}
		for _, kv := range perKind[kind] {
			k := kv[0]
			if isMP4 && strings.EqualFold(k, "title") {
				k = "handler_name" // MP4 keeps a track's name there (both shows "X / X")
			}
			args = append(args, fmt.Sprintf("-metadata:s:%s:%d", sk, i), k+"="+fillMetaVars(kv[1], tv))
		}
	}

	args = append(args, outputFile, "-y")
	cmd := exec.Command(FFmpegBin(), args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg metadata: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
