package modules

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/gotd/td/tg"

	"azml-go/helper/ext"
	"azml-go/helper/telegram"
	"azml-go/types"
)

// /us → Leech → Thumb Watermark: a text and/or a logo on the thumbnail of the leeched files.

func resetWM(u *types.UserSettings) {
	u.WMOn, u.WMSet, u.WMText, u.WMLogo, u.WMPos, u.WMSize, u.WMOpacity = false, false, "", nil, "", "", 0
}

func wmChanged(u *types.UserSettings) bool {
	return u.WMOn || u.WMSet || u.WMText != "" || len(u.WMLogo) > 0 || u.WMPos != "" || u.WMSize != "" || u.WMOpacity != 0
}

func wmTextValue(u *types.UserSettings) string {
	if u.WMText != "" {
		return "<code>" + telegram.EscapeHTML(u.WMText) + "</code>"
	}
	return "Not Exists"
}

func wmLogoValue(u *types.UserSettings) string {
	if len(u.WMLogo) > 0 {
		return "<i>Exists</i>"
	}
	return "Not Exists"
}

func (m *SettingsModule) buildWMMenu(u *types.UserSettings) (string, *telegram.ButtonMaker) {
	text := "㊂ <b><u>Thumbnail Watermark :</u></b>\n\n" +
		"<blockquote><b>╭</b> <b>Watermark :</b> <i>" + onOff(u.WMOn) + "</i>\n" +
		"<b>┊</b> <b>Text :</b> " + wmTextValue(u) + "\n" +
		"<b>┊</b> <b>Logo :</b> " + wmLogoValue(u) + "\n" +
		"<b>┊</b> <b>Position :</b> <i>" + ext.WMPosName(u) + "</i>\n" +
		"<b>┊</b> <b>Size :</b> <i>" + ext.WMSizeName(u) + "</i>\n" +
		fmt.Sprintf("<b>╰</b> <b>Opacity :</b> <i>%d%%</i></blockquote>\n\n", ext.WMOpacityOf(u)) +
		"➲ <b>Description :</b> <i>A text or a logo on the thumbnail of your leeched files. Only the thumbnail, the file itself is not touched</i>"
	btn := telegram.NewButtonMaker()
	toggle := func(label string, on bool, data string) {
		if on {
			btn.IButtonStyled("✓ "+label, data, "success")
		} else {
			btn.IButton(label, data)
		}
	}
	uid := u.UserID
	toggle("Watermark", u.WMOn, fmt.Sprintf("userset %d wm_toggle", uid))
	btn.Row()
	toggle("Text", u.WMText != "", fmt.Sprintf("userset %d lwm_text", uid))
	toggle("Logo", len(u.WMLogo) > 0, fmt.Sprintf("userset %d lwm_logo", uid))
	btn.Row()
	btn.IButton("Position", fmt.Sprintf("userset %d wm_pos", uid))
	btn.IButton("Size", fmt.Sprintf("userset %d wm_size", uid))
	btn.IButton("Opacity", fmt.Sprintf("userset %d wm_op", uid))
	btn.Row()
	if u.WMText != "" || len(u.WMLogo) > 0 {
		btn.IButton("Preview", fmt.Sprintf("userset %d wm_preview", uid))
	}
	if wmChanged(u) {
		btn.IButtonStyled("Reset Watermark", fmt.Sprintf("userset %d wm_reset", uid), "danger")
	}
	btn.Row()
	btn.IButtonStyled("Back", fmt.Sprintf("userset %d leech", uid), "primary")
	btn.IButtonStyled("Close", fmt.Sprintf("userset %d close", uid), "danger")
	btn.Row()
	return text, btn
}

func (m *SettingsModule) buildWMTextPage(u *types.UserSettings) (string, *telegram.ButtonMaker) {
	text := "㊂ <b><u>Watermark Text :</u></b>\n\n" +
		"➲ <b>Text :</b> " + wmTextValue(u) + "\n\n" +
		"➲ <b>Description :</b> <i>The text on the thumbnail, e.g. your channel</i>"
	btn := telegram.NewButtonMaker()
	subMenuButtons(btn, u.UserID, "Text", "edit_wmtext", "del_wmtext", "lwm", u.WMText != "")
	return text, btn
}

func (m *SettingsModule) buildWMLogoPage(u *types.UserSettings, note string) (string, *telegram.ButtonMaker) {
	text := ""
	if note != "" {
		text = note + "\n\n"
	}
	text += "㊂ <b><u>Watermark Logo :</u></b>\n\n" +
		"➲ <b>Logo :</b> " + wmLogoValue(u) + "\n\n" +
		"➲ <b>Description :</b> <i>An image on the thumbnail. A PNG with a transparent background looks best</i>"
	btn := telegram.NewButtonMaker()
	if len(u.WMLogo) > 0 {
		btn.IButton("View Logo", fmt.Sprintf("userset %d wm_vlogo", u.UserID))
		btn.Row()
	}
	subMenuButtons(btn, u.UserID, "Logo", "wm_clogo", "del_wmlogo", "lwm", len(u.WMLogo) > 0)
	return text, btn
}

func nextIn[T comparable](list []T, cur T) T {
	for i, v := range list {
		if v == cur {
			return list[(i+1)%len(list)]
		}
	}
	return list[0]
}

func (m *SettingsModule) handleWMCallback(ctx context.Context, peer tg.InputPeerClass, queryID int64, msgID int, u *types.UserSettings, action string, parts []string) {
	save := func() { go func(usr *types.UserSettings) { _ = ext.DB.SaveUser(usr) }(u) }
	show := func(text string, btn *telegram.ButtonMaker, note string) {
		_ = m.sender.EditMessageWithButtons(ctx, peer, msgID, text, btn, 2)
		_ = m.sender.AnswerCallback(ctx, queryID, note, false)
	}
	uid := u.UserID
	switch action {
	case "lwm", "wm_toggle", "wm_pos", "wm_size", "wm_op":
		note := ""
		switch action {
		case "wm_toggle":
			u.WMOn, u.WMSet = !u.WMOn, true
			note = "Watermark is now " + onOff(u.WMOn)
		case "wm_pos":
			u.WMPos = nextIn(ext.WMPositions, ext.WMPosOf(u))
			note = "Position: " + ext.WMPosName(u)
		case "wm_size":
			u.WMSize = nextIn(ext.WMSizes, ext.WMSizeOf(u))
			note = "Size: " + ext.WMSizeName(u)
		case "wm_op":
			u.WMOpacity = nextIn(ext.WMOpacities, ext.WMOpacityOf(u))
			note = fmt.Sprintf("Opacity: %d%%", u.WMOpacity)
		}
		if action != "lwm" {
			save()
		}
		ext.ClearPendingThumbSession(uid)
		text, btn := m.buildWMMenu(u)
		show(text, btn, note)

	case "lwm_text":
		text, btn := m.buildWMTextPage(u)
		show(text, btn, "")
	case "del_wmtext":
		u.WMText = ""
		save()
		text, btn := m.buildWMTextPage(u)
		show(text, btn, "Watermark Text deleted")

	case "lwm_logo":
		ext.ClearPendingThumbSession(uid)
		text, btn := m.buildWMLogoPage(u, "")
		show(text, btn, "")
	case "del_wmlogo":
		ext.ClearPendingThumbSession(uid)
		u.WMLogo = nil
		save()
		text, btn := m.buildWMLogoPage(u, "")
		show(text, btn, "Watermark Logo deleted")
	case "wm_clogo": // the page stays, the request comes under it (like the thumbnail)
		ext.SetPendingWMLogoSession(uid, telegram.PeerToChatID(peer), msgID, 60*time.Second)
		text, _ := m.buildWMLogoPage(u, "")
		btn := telegram.NewButtonMaker()
		btn.IButton("Stop Change", fmt.Sprintf("userset %d lwm_logo", uid))
		if len(u.WMLogo) > 0 {
			btn.IButton("↻ Delete", fmt.Sprintf("userset %d del_wmlogo", uid))
		}
		btn.Row()
		btn.IButtonStyled("Back", fmt.Sprintf("userset %d lwm", uid), "primary")
		btn.IButtonStyled("Close", fmt.Sprintf("userset %d close", uid), "danger")
		btn.Row()
		show(text+"\n\nSend a photo or a PNG image to save it as the watermark logo.\n<b>Timeout:</b> 60 sec", btn, "")
	case "wm_vlogo":
		if len(u.WMLogo) == 0 {
			_ = m.sender.AnswerCallback(ctx, queryID, "No logo set!", true)
			return
		}
		p := filepath.Join(os.TempDir(), fmt.Sprintf("wmlogo_view_%s.png", ext.RandomHex(4)))
		if os.WriteFile(p, u.WMLogo, 0o644) != nil {
			_ = m.sender.AnswerCallback(ctx, queryID, "Can't read the logo", true)
			return
		}
		defer os.Remove(p)
		m.sendClosablePhoto(ctx, peer, queryID, p, "⌬ <b>Your Watermark Logo</b>", uid)

	case "wm_preview":
		sample := u.CustomThumb
		if _, err := os.Stat(sample); sample == "" || err != nil {
			sample = filepath.Join(os.TempDir(), fmt.Sprintf("wm_sample_%s.jpg", ext.RandomHex(4)))
			defer os.Remove(sample)
			if exec.Command(ext.FFmpegBin(), "-hide_banner", "-loglevel", "error", "-f", "lavfi",
				"-i", "gradients=s=640x360:c0=0x2b5876:c1=0x4e4376:n=2", "-frames:v", "1", sample, "-y").Run() != nil {
				_ = exec.Command(ext.FFmpegBin(), "-hide_banner", "-loglevel", "error", "-f", "lavfi",
					"-i", "color=c=0x2b5876:s=640x360", "-frames:v", "1", sample, "-y").Run()
			}
		}
		on := u.WMOn
		u.WMOn = true // a preview also while it is off
		out := ext.WatermarkThumb(sample, u)
		u.WMOn = on
		if out == sample {
			_ = m.sender.AnswerCallback(ctx, queryID, "Could not draw the watermark", true)
			return
		}
		defer os.Remove(out)
		m.sendClosablePhoto(ctx, peer, queryID, out, "⌬ <b>Watermark Preview</b>", uid)

	case "wm_reset": // like Reset Setting: asks first
		btn := telegram.NewButtonMaker()
		btn.IButtonStyled("✓", fmt.Sprintf("userset %d wm_reset_now y", uid), "success")
		btn.IButtonStyled("✘", fmt.Sprintf("userset %d wm_reset_now n", uid), "danger")
		btn.Row()
		btn.IButtonStyled("Close", fmt.Sprintf("userset %d close", uid), "danger")
		btn.Row()
		show("Do you want to Reset Watermark ?", btn, "")
	case "wm_reset_now":
		note := ""
		if len(parts) >= 4 && parts[3] == "y" {
			resetWM(u)
			save()
			note = "Watermark reset to default!"
		}
		text, btn := m.buildWMMenu(u)
		_ = m.sender.EditMessageWithButtons(ctx, peer, msgID, text, btn, 2)
		_ = m.sender.AnswerCallback(ctx, queryID, note, note != "")
	}
}

func (m *SettingsModule) sendClosablePhoto(ctx context.Context, peer tg.InputPeerClass, queryID int64, path, caption string, uid int64) {
	closeBtn := telegram.NewButtonMaker()
	closeBtn.IButtonStyled("Close", fmt.Sprintf("start_close %d", uid), "danger") // deletes only this photo
	if _, err := m.sender.SendLocalPhoto(ctx, peer, path, caption, 0, closeBtn.BuildMenu(1)); err != nil {
		_ = m.sender.AnswerCallback(ctx, queryID, fmt.Sprintf("Error: %v", err), true)
		return
	}
	_ = m.sender.AnswerCallback(ctx, queryID, "", false)
}
