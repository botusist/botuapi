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

func TestIncomingChatEventFilter(t *testing.T) {
	for _, tc := range []struct {
		name  string
		event *events.Message
		want  bool
	}{
		{"nil event", nil, false},
		{"nil message", &events.Message{}, false},
		{"own message", &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{IsFromMe: true}}, Message: &waE2E.Message{Conversation: proto.String("oi")}}, false},
		{"protocol update", &events.Message{Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{}}}, false},
		{"text", &events.Message{Message: &waE2E.Message{Conversation: proto.String("oi")}}, true},
		{"image", &events.Message{Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isIncomingChatEvent(tc.event); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestQuickReplyUsesWebCompatibleVersion(t *testing.T) {
	button := &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{Name: proto.String("quick_reply"), ButtonParamsJSON: proto.String(`{"id":"yes","display_text":"Sim"}`)}
	message := quickReplyMessage("Escolha", "Rodape", []*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{button})
	interactive := message.GetInteractiveMessage()
	flow := interactive.GetNativeFlowMessage()
	if flow.GetMessageVersion() != 1 || len(flow.GetButtons()) != 1 || flow.GetButtons()[0].GetButtonParamsJSON() != button.GetButtonParamsJSON() || interactive.GetBody().GetText() != "Escolha" || interactive.GetFooter().GetText() != "Rodape" {
		t.Fatal("quick reply content or version changed unexpectedly")
	}
}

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
