package session

import (
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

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
