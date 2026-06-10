package mcpserver

import (
	"reflect"
	"testing"
)

func TestRender(t *testing.T) {
	tmpl := "{{recipient_name|ご担当者様}}\n{{sender_org}}{{sender_title}}の{{sender_name}}です。\n署名: {{sender_contact}}"

	t.Run("known recipient + full sender", func(t *testing.T) {
		out, un := Render(tmpl, RenderValues{
			SenderOrg: "テスト団体", SenderName: "山田", SenderTitle: "代表",
			SenderContact: "test@example.test", RecipientName: "田中",
		})
		want := "田中\nテスト団体代表の山田です。\n署名: test@example.test"
		if out != want {
			t.Errorf("got %q, want %q", out, want)
		}
		if len(un) != 0 {
			t.Errorf("unexpected unsubstituted: %v", un)
		}
	})

	t.Run("unknown recipient triggers fallback", func(t *testing.T) {
		out, un := Render(tmpl, RenderValues{
			SenderOrg: "テスト団体", SenderName: "山田", SenderTitle: "代表", SenderContact: "x",
			// RecipientName empty -> fallback fires.
		})
		if got := out[:len("ご担当者様")]; got != "ご担当者様" {
			t.Errorf("fallback did not fire, got prefix %q", got)
		}
		if len(un) != 0 {
			t.Errorf("unexpected unsubstituted: %v", un)
		}
	})

	t.Run("missing value, no fallback -> unsubstituted", func(t *testing.T) {
		_, un := Render("{{sender_org}}{{sender_name}}", RenderValues{SenderOrg: "団体"})
		if !reflect.DeepEqual(un, []string{"sender_name"}) {
			t.Errorf("unsubstituted = %v, want [sender_name]", un)
		}
	})
}
