package telegram

import (
	"reflect"
	"strings"

	"azml-go/config"
)

type Commands struct {
	Start       []string
	Leech       []string
	Mirror      []string
	Ytdl        []string
	Status      []string
	Cancel      []string
	CancelAll   []string
	Authorize   []string
	UnAuthorize []string
	AddSudo     []string
	RmSudo      []string
	AddPremium  []string
	RmPremium   []string
	Premium     []string
	Dump        []string
	Blacklist   []string
	RmBlacklist []string
	Users       []string
	History     []string
	Ping        []string
	Stats       []string
	Restart     []string
	Help        []string
	Log         []string
	DBInfo      []string
	Cover       []string
	Poster      []string
	Shell       []string
	UserSetting []string
	BotSetting  []string
	Speedtest   []string
	MediaInfo   []string
	Broadcast   []string
	Imdb        []string
	Anime       []string
	AutoRename  []string
	ForceStart  []string
	Search      []string
	Count       []string
	List        []string
}

var BotCommands Commands

// activeSuffix: the CMD_SUFFIX the commands were made with at start. A new CMD_SUFFIX in /bs
// works only after a restart, so the commands shown in messages use this one too (else a bot
// answering /dump would say "send /dump2").
var (
	activeSuffix    string
	activeSuffixSet bool
)

// Suffix is the CMD_SUFFIX the bot answers to now.
func Suffix() string {
	if activeSuffixSet {
		return activeSuffix
	}
	return config.Get().CmdSuffix
}

func InitCommands() {
	suffix := config.Get().CmdSuffix
	activeSuffix, activeSuffixSet = suffix, true

	BotCommands = Commands{
		Start: []string{
			"start" + suffix,
			"start",
		},
		Leech: []string{
			"leech" + suffix,
			"l" + suffix,
			"zipleech" + suffix,
			"zl" + suffix,
			"unzipleech" + suffix,
			"uzl" + suffix,
		},
		Mirror: []string{
			"mirror" + suffix,
			"m" + suffix,
		},
		Ytdl: []string{
			"ytdl" + suffix,
			"y" + suffix,
			"ytdlleech" + suffix,
			"yl" + suffix,
			"ytdlzip" + suffix,
			"yz" + suffix,
			"ytdlzipleech" + suffix,
			"yzl" + suffix,
		},
		Status: []string{
			"status" + suffix,
			"s" + suffix,
			"statusall", // all the bots, like the Python bot
		},
		Cancel: []string{
			"cancel" + suffix,
			"c" + suffix,
			"del" + suffix,
		},
		CancelAll: []string{
			"cancelall" + suffix,
			"ca" + suffix,
			"cancelallbot", // all the bots
		},
		Authorize: []string{
			"authorize" + suffix,
			"a" + suffix,
		},
		UnAuthorize: []string{
			"unauthorize" + suffix,
			"ua" + suffix,
		},
		AddSudo: []string{
			"addsudo" + suffix,
			"as" + suffix,
		},
		RmSudo: []string{
			"rmsudo" + suffix,
			"rs" + suffix,
		},
		AddPremium: []string{
			"addpremium" + suffix,
			"addpremuim" + suffix,
			"ap" + suffix,
		},
		RmPremium: []string{
			"rmpremium" + suffix,
			"rmpremuim" + suffix,
			"removepremium" + suffix,
			"removepremuim" + suffix,
			"rp" + suffix,
		},
		Dump: []string{
			"dump" + suffix,
		},
		Premium: []string{
			"premium" + suffix,
			"premuim" + suffix,
		},
		Blacklist: []string{
			"blacklist" + suffix,
			"bl" + suffix,
		},
		RmBlacklist: []string{
			"rmblacklist" + suffix,
			"rbl" + suffix,
		},
		History: []string{
			"history" + suffix,
		},
		Users: []string{
			"users" + suffix,
			"authlist" + suffix,
			"sudolist" + suffix,
			"blacklisted" + suffix,
		},
		Ping: []string{
			"ping" + suffix,
		},
		Stats: []string{
			"stats" + suffix,
			"st" + suffix,
		},
		Restart: []string{
			"restart" + suffix,
			"r" + suffix,
			"restartall", // all the bots
		},
		Help: []string{
			"help" + suffix,
			"h" + suffix,
		},
		Log: []string{
			"log" + suffix,
		},
		DBInfo: []string{
			"dbinfo" + suffix,
		},
		Cover: []string{
			"cover" + suffix,
		},
		Poster: []string{
			"poster" + suffix,
			"p" + suffix,
		},
		Shell: []string{
			"shell" + suffix,
			"exec" + suffix,
		},
		UserSetting: []string{
			"usetting" + suffix,
			"us" + suffix,
			"usersetting" + suffix,
			"usersettings" + suffix,
			"setthumb" + suffix,
			"t" + suffix,
			"thumb" + suffix,
		},
		BotSetting: []string{
			"bsetting" + suffix,
			"bs" + suffix,
			"botsetting" + suffix,
			"botsettings" + suffix,
		},
		Speedtest: []string{
			"speedtest" + suffix,
			"sp" + suffix,
			"speed" + suffix,
		},
		MediaInfo: []string{
			"mediainfo" + suffix,
			"mi" + suffix,
		},
		ForceStart: []string{
			"forcestart" + suffix,
			"fs" + suffix,
		},
		Search: []string{
			"search" + suffix,
			"ts" + suffix,
		},
		Count: []string{
			"count" + suffix,
			"cnt" + suffix,
		},
		List: []string{
			"list" + suffix,
			"gdsearch" + suffix,
		},
		Broadcast: []string{
			"broadcast" + suffix,
			"bc" + suffix,
		},
		Imdb: []string{
			"imdb" + suffix,
		},
		Anime: []string{
			"anime" + suffix,
			"anilist" + suffix,
			"al" + suffix,
		},
		AutoRename: []string{
			"autorename" + suffix,
			"ar" + suffix,
		},
	}
}

var (
	CurrentBotUsername string
)

func SetBotUsername(u string) {
	CurrentBotUsername = strings.TrimPrefix(strings.TrimSpace(u), "@")
}

func MatchCommand(text string, targets []string, botUsername ...string) bool {
	if !strings.HasPrefix(text, "/") {
		return false
	}
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return false
	}
	cmd := strings.TrimPrefix(parts[0], "/")

	ourBot := CurrentBotUsername
	if len(botUsername) > 0 && botUsername[0] != "" {
		ourBot = strings.TrimPrefix(strings.TrimSpace(botUsername[0]), "@")
	}

	if atIdx := strings.Index(cmd, "@"); atIdx != -1 {
		botTarget := cmd[atIdx+1:]
		if ourBot != "" {
			if !strings.EqualFold(botTarget, ourBot) {
				return false
			}
		} else {
			// If our bot username is not set yet, but an explicit @bot tag is given, do not accept foreign commands
			return false
		}
		cmd = cmd[:atIdx]
	}
	cmd = strings.ToLower(cmd)
	for _, t := range targets {
		if cmd == strings.ToLower(t) {
			return true
		}
	}
	return false
}

func (c *Commands) IsAnyCommand(text string, botUsername ...string) bool {
	if !strings.HasPrefix(text, "/") {
		return false
	}
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return false
	}
	cmdToken := strings.TrimPrefix(parts[0], "/")

	ourBot := CurrentBotUsername
	if len(botUsername) > 0 && botUsername[0] != "" {
		ourBot = strings.TrimPrefix(strings.TrimSpace(botUsername[0]), "@")
	}

	if atIdx := strings.Index(cmdToken, "@"); atIdx != -1 {
		botTarget := cmdToken[atIdx+1:]
		if ourBot != "" {
			if !strings.EqualFold(botTarget, ourBot) {
				return false
			}
		} else {
			return false
		}
		cmdToken = cmdToken[:atIdx]
	}
	if strings.Contains(cmdToken, "_") {
		cmdToken = strings.SplitN(cmdToken, "_", 2)[0]
	}
	cmdToken = strings.ToLower(cmdToken)

	// every []string field of Commands, so a new command can not be forgotten here
	var allLists [][]string
	v := reflect.ValueOf(*c)
	for i := 0; i < v.NumField(); i++ {
		if list, ok := v.Field(i).Interface().([]string); ok {
			allLists = append(allLists, list)
		}
	}

	for _, list := range allLists {
		for _, target := range list {
			if cmdToken == strings.ToLower(target) {
				return true
			}
		}
	}
	return false
}

func MatchSingleCommand(text, target string, botUsername ...string) bool {
	return MatchCommand(text, []string{target}, botUsername...)
}

// MatchCancelCommand checks if text is a cancel command (/cancel, /cancel_GID, /del, /del_GID) and extracts the GID
func MatchCancelCommand(text string, botUsername ...string) (bool, string) {
	if !strings.HasPrefix(text, "/") {
		return false, ""
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false, ""
	}
	cmdToken := strings.TrimPrefix(fields[0], "/")

	ourBot := CurrentBotUsername
	if len(botUsername) > 0 && botUsername[0] != "" {
		ourBot = strings.TrimPrefix(strings.TrimSpace(botUsername[0]), "@")
	}

	if atIdx := strings.Index(cmdToken, "@"); atIdx != -1 {
		botTarget := cmdToken[atIdx+1:]
		if ourBot != "" {
			if !strings.EqualFold(botTarget, ourBot) {
				return false, ""
			}
		} else {
			return false, ""
		}
		cmdToken = cmdToken[:atIdx]
	}

	// Do not match cancelall
	if strings.HasPrefix(strings.ToLower(cmdToken), "cancelall") {
		return false, ""
	}

	// Check underscore format: /cancel_GID or /del_GID
	if strings.Contains(cmdToken, "_") {
		parts := strings.SplitN(cmdToken, "_", 2)
		cmdBase := strings.ToLower(parts[0])
		for _, c := range BotCommands.Cancel {
			if cmdBase == strings.ToLower(c) {
				return true, parts[1]
			}
		}
	}

	// Check space format: /cancel GID or /del GID
	cmdBase := strings.ToLower(cmdToken)
	for _, c := range BotCommands.Cancel {
		if cmdBase == strings.ToLower(c) {
			gid := ""
			if len(fields) > 1 {
				gid = fields[1]
			}
			return true, gid
		}
	}

	return false, ""
}

// IsThumbCommand: /t /thumb /setthumb (with this bot's suffix) or /us thumb, e.g. as a photo
// caption. With CMD_SUFFIX only this bot's command matches (/t2 is not /t).
func IsThumbCommand(text, botUsername string) bool {
	suffix := Suffix()
	if MatchCommand(text, []string{"t" + suffix, "thumb" + suffix, "setthumb" + suffix}, botUsername) {
		return true
	}
	parts := strings.Fields(strings.ToLower(text))
	return len(parts) >= 2 && parts[1] == "thumb" &&
		MatchCommand(parts[0], []string{"us" + suffix, "usetting" + suffix, "usersetting" + suffix}, botUsername)
}

// IsCancelCommand: /cancel of this bot (with CMD_SUFFIX /cancel2 for the second bot).
func IsCancelCommand(text, botUsername string) bool {
	return MatchCommand(strings.TrimSpace(text), []string{"cancel" + Suffix()}, botUsername)
}

// Cmd: "/name" with this bot's CMD_SUFFIX, for texts that show a command (/log2 clear ...).
func Cmd(name string) string {
	return "/" + name + Suffix()
}
