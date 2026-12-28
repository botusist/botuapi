package session

import (
	"context"
	"testing"

	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestWebhookSenderPrefersPhoneNumberOverLID(t *testing.T) {
	info := types.MessageInfo{MessageSource: types.MessageSource{
		Sender:    types.NewJID("214215805665451", types.HiddenUserServer),
		SenderAlt: types.NewJID("5511999999999", types.DefaultUserServer),
	}}

	got := webhookSender(context.Background(), nil, info)
	if got.User != "5511999999999" || got.Server != types.DefaultUserServer {
		t.Fatalf("got %s, expected phone-number JID", got)
	}
}

func TestWebhookSenderKeepsPhoneNumberSender(t *testing.T) {
	info := types.MessageInfo{MessageSource: types.MessageSource{
		Sender:    types.NewJID("5511888888888", types.DefaultUserServer),
		SenderAlt: types.NewJID("214215805665451", types.HiddenUserServer),
	}}

	got := webhookSender(context.Background(), nil, info)
	if got.User != "5511888888888" || got.Server != types.DefaultUserServer {
		t.Fatalf("got %s, expected original phone-number JID", got)
	}
}

func TestSelectedIDFromNativeFlow(t *testing.T) {
	message := &waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{
		InteractiveResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage_{
			NativeFlowResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage{
				Name: proto.String("quick_reply"), ParamsJSON: proto.String(`{"display_text":"Vendas","id":"vendas"}`),
			},
		},
	}}
	id, kind := selectedID(message)
	if id != "vendas" || kind != "quick_reply" {
		t.Fatalf("got id=%q kind=%q", id, kind)
	}
	if text := selectedButtonText(message); text != "Vendas" {
		t.Fatalf("got text=%q", text)
	}
}

func TestSelectedIDFromLegacyDisplayText(t *testing.T) {
	message := &waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{
		Response: &waE2E.ButtonsResponseMessage_SelectedDisplayText{SelectedDisplayText: "Suporte"},
	}}

	id, kind := selectedID(message)
	if id != "Suporte" || kind != "legacy_button" {
		t.Fatalf("got id=%q kind=%q", id, kind)
	}
	if text := selectedButtonText(message); text != "Suporte" {
		t.Fatalf("got text=%q", text)
	}
}

func TestSelectedIDFromNativeFlowDisplayTextOnly(t *testing.T) {
	message := &waE2E.Message{InteractiveResponseMessage: &waE2E.InteractiveResponseMessage{
		InteractiveResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage_{
			NativeFlowResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage{
				Name: proto.String("quick_reply"), ParamsJSON: proto.String(`{"display_text":"Suporte"}`),
			},
		},
	}}

	id, kind := selectedID(message)
	if id != "Suporte" || kind != "quick_reply" {
		t.Fatalf("got id=%q kind=%q", id, kind)
	}
}

func TestMessageReaction(t *testing.T) {
	event := &events.Message{Message: &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{
		Key:  &waCommon.MessageKey{ID: proto.String("3EB012345678")},
		Text: proto.String("👍"),
	}}}

	reaction := messageReaction(context.Background(), nil, event)
	if reaction == nil || reaction.GetKey().GetID() != "3EB012345678" || reaction.GetText() != "👍" {
		t.Fatalf("unexpected reaction: %+v", reaction)
	}
}

func TestSelectedIDFromList(t *testing.T) {
	message := &waE2E.Message{ListResponseMessage: &waE2E.ListResponseMessage{
		SingleSelectReply: &waE2E.ListResponseMessage_SingleSelectReply{SelectedRowID: proto.String("row-42")},
	}}
	id, kind := selectedID(message)
	if id != "row-42" || kind != "list" {
		t.Fatalf("got id=%q kind=%q", id, kind)
	}
}
