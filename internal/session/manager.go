package session

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/botuapi/server/internal/logging"
	appstore "github.com/botuapi/server/internal/store"
	"github.com/botuapi/server/internal/webhook"
)

var digitsOnly = regexp.MustCompile(`^[1-9][0-9]{7,14}$`)

type QR struct {
	Code      string    `json:"code"`
	PNGBase64 string    `json:"png_base64"`
	ExpiresAt time.Time `json:"expires_at"`
}

type runtime struct {
	mu         sync.Mutex
	client     *whatsmeow.Client
	qr         *QR
	connecting bool
}

type Manager struct {
	mu               sync.RWMutex
	runtimes         map[string]*runtime
	store            *appstore.Store
	container        *sqlstore.Container
	dispatcher       *webhook.Dispatcher
	logger           *slog.Logger
	mediaDir         string
	mediaCleanupMu   sync.Mutex
	lastMediaCleanup time.Time
}

func NewManager(store *appstore.Store, container *sqlstore.Container, dispatcher *webhook.Dispatcher, logger *slog.Logger) *Manager {
	return &Manager{runtimes: make(map[string]*runtime), store: store, container: container, dispatcher: dispatcher, logger: logger, mediaDir: "data/incoming-media"}
}

func (m *Manager) SetMediaDir(dir string) { m.mediaDir = dir }

func (m *Manager) Restore(ctx context.Context) error {
	sessions, err := m.store.ListSessions(ctx)
	if err != nil {
		return err
	}
	for _, item := range sessions {
		if item.DeviceJID == "" {
			m.addClient(item.ID, m.container.NewDevice())
			continue
		}
		jid, err := types.ParseJID(item.DeviceJID)
		if err != nil {
			_ = m.store.SetState(ctx, item.ID, "error", "device JID persistido e invalido")
			continue
		}
		device, err := m.container.GetDevice(ctx, jid)
		if err != nil {
			_ = m.store.SetState(ctx, item.ID, "error", "credenciais whatsmeow nao encontradas")
			continue
		}
		if device == nil {
			_ = m.store.SetState(ctx, item.ID, "error", "credenciais whatsmeow nao encontradas")
			continue
		}
		m.addClient(item.ID, device)
	}
	return nil
}

func (m *Manager) RestoreConnections(ctx context.Context) {
	sessions, err := m.store.ListSessions(ctx)
	if err != nil {
		m.logger.Error("falha ao listar sessoes para restauracao", "error", err)
		return
	}
	for _, item := range sessions {
		if item.DeviceJID != "" && item.State != "logged_out" {
			if err := m.Connect(ctx, item.ID); err != nil {
				m.logger.Warn("reconexao inicial falhou", "session_id", item.ID, "error", err)
			}
		}
	}
}

func (m *Manager) addClient(id string, device *waStore.Device) {
	client := whatsmeow.NewClient(device, logging.NewWhatsmeow(m.logger, "session/"+id))
	rt := &runtime{client: client}
	client.AddEventHandler(func(evt any) { m.handleEvent(id, rt, evt) })
	m.mu.Lock()
	m.runtimes[id] = rt
	m.mu.Unlock()
}

func (m *Manager) Create(ctx context.Context, companyID, name, webhookURL string) (appstore.Session, error) {
	if strings.TrimSpace(name) == "" {
		return appstore.Session{}, errors.New("name e obrigatorio")
	}
	if err := webhook.ValidateURL(ctx, webhookURL); err != nil {
		return appstore.Session{}, err
	}
	now := time.Now().UTC()
	item := appstore.Session{ID: "ses_" + strings.ReplaceAll(uuid.NewString(), "-", ""), CompanyID: companyID, Name: strings.TrimSpace(name), WebhookURL: webhookURL, State: "created", CreatedAt: now, UpdatedAt: now}
	if err := m.store.CreateSession(ctx, item); err != nil {
		return appstore.Session{}, err
	}
	m.addClient(item.ID, m.container.NewDevice())
	return item, nil
}

func (m *Manager) Get(ctx context.Context, id string) (appstore.Session, error) {
	item, err := m.store.GetSession(ctx, id)
	if err != nil {
		return item, err
	}
	if rt, ok := m.runtime(id); ok {
		if rt.client.IsConnected() && rt.client.IsLoggedIn() {
			item.State = "connected"
		}
	}
	return item, nil
}

func (m *Manager) List(ctx context.Context, companyID string) ([]appstore.Session, error) {
	return m.store.ListSessionsByCompany(ctx, companyID)
}

func (m *Manager) runtime(id string) (*runtime, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rt, ok := m.runtimes[id]
	return rt, ok
}

func (m *Manager) Connect(ctx context.Context, id string) error {
	rt, ok := m.runtime(id)
	if !ok {
		return appstore.ErrNotFound
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.connecting {
		return errors.New("uma tentativa de conexao ja esta em andamento")
	}
	if rt.client.IsConnected() {
		return nil
	}
	rt.connecting = true
	defer func() { rt.connecting = false }()
	if rt.client.Store.ID == nil {
		// The QR stream must outlive the HTTP /connect request. Using the request
		// context here would cancel QR rotation as soon as the response is sent.
		qrChannel, err := rt.client.GetQRChannel(context.Background())
		if err != nil {
			return fmt.Errorf("iniciar canal QR: %w", err)
		}
		go m.consumeQR(id, rt, qrChannel)
	}
	if err := m.store.SetState(ctx, id, "connecting", ""); err != nil {
		return err
	}
	// ConnectContext would bind the websocket and automatic reconnect loop to
	// the short-lived HTTP request. Connect uses the client's durable event
	// context; Disconnect/Close still terminate it explicitly.
	if err := rt.client.Connect(); err != nil {
		_ = m.store.SetState(context.Background(), id, "temporary_failure", err.Error())
		return fmt.Errorf("conectar WhatsApp: %w", err)
	}
	return nil
}

func (m *Manager) consumeQR(id string, rt *runtime, channel <-chan whatsmeow.QRChannelItem) {
	for item := range channel {
		if item.Event == whatsmeow.QRChannelEventCode {
			png, err := qrcode.Encode(item.Code, qrcode.Medium, 320)
			if err != nil {
				m.logger.Error("falha ao renderizar QR", "session_id", id, "error", err)
				continue
			}
			rt.mu.Lock()
			rt.qr = &QR{Code: item.Code, PNGBase64: base64.StdEncoding.EncodeToString(png), ExpiresAt: time.Now().UTC().Add(item.Timeout)}
			rt.mu.Unlock()
			_ = m.store.SetState(context.Background(), id, "waiting_qr", "")
		} else if item.Event != "success" {
			lastError := item.Event
			if item.Error != nil {
				lastError = item.Error.Error()
			}
			_ = m.store.SetState(context.Background(), id, "temporary_failure", lastError)
		}
	}
}

func (m *Manager) GetQR(id string) (QR, error) {
	rt, ok := m.runtime(id)
	if !ok {
		return QR{}, appstore.ErrNotFound
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.qr == nil || time.Now().After(rt.qr.ExpiresAt) {
		return QR{}, errors.New("QR ainda nao disponivel ou expirado; solicite connect novamente")
	}
	return *rt.qr, nil
}

func (m *Manager) Disconnect(ctx context.Context, id string) error {
	rt, ok := m.runtime(id)
	if !ok {
		return appstore.ErrNotFound
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.client.Disconnect()
	rt.qr = nil
	return m.store.SetState(ctx, id, "disconnected", "")
}

func (m *Manager) Reconnect(ctx context.Context, id string) error {
	if err := m.Disconnect(ctx, id); err != nil {
		return err
	}
	return m.Connect(ctx, id)
}

func (m *Manager) Logout(ctx context.Context, id string) error {
	rt, ok := m.runtime(id)
	if !ok {
		return appstore.ErrNotFound
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.client.Store.ID == nil {
		return errors.New("sessao ainda nao esta pareada")
	}
	if err := rt.client.Logout(ctx); err != nil {
		return err
	}
	rt.qr = nil
	if err := m.store.SetDeviceJID(ctx, id, ""); err != nil {
		return err
	}
	if err := m.store.SetState(ctx, id, "logged_out", ""); err != nil {
		return err
	}
	// Logout deletes the device from the whatsmeow store. Install a fresh store
	// so the same public session can be paired again.
	newClient := whatsmeow.NewClient(m.container.NewDevice(), logging.NewWhatsmeow(m.logger, "session/"+id))
	newClient.AddEventHandler(func(evt any) { m.handleEvent(id, rt, evt) })
	rt.client = newClient
	return nil
}

func (m *Manager) Delete(ctx context.Context, id string) error {
	rt, ok := m.runtime(id)
	if !ok {
		return appstore.ErrNotFound
	}
	rt.mu.Lock()
	rt.client.Disconnect()
	if rt.client.Store.ID != nil {
		if err := m.container.DeleteDevice(ctx, rt.client.Store); err != nil {
			rt.mu.Unlock()
			return err
		}
	}
	rt.mu.Unlock()
	if err := m.store.DeleteSession(ctx, id); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.runtimes, id)
	m.mu.Unlock()
	return nil
}

type SendResult struct {
	RequestID string    `json:"request_id,omitempty"`
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	State     string    `json:"state"`
}

type Button struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
type URLButton struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	URL  string `json:"url"`
}
type ListRow struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}
type ListSection struct {
	Title string    `json:"title"`
	Rows  []ListRow `json:"rows"`
}

func (m *Manager) SendText(ctx context.Context, sessionID, to, text string) (SendResult, error) {
	if strings.TrimSpace(text) == "" {
		return SendResult{}, errors.New("text e obrigatorio")
	}
	return m.send(ctx, sessionID, to, &waE2E.Message{Conversation: proto.String(text)})
}

func (m *Manager) SendButtons(ctx context.Context, sessionID, to, text, footer string, buttons []Button) (SendResult, error) {
	if len(buttons) == 0 || len(buttons) > 3 {
		return SendResult{}, errors.New("buttons deve conter de 1 a 3 itens")
	}
	nativeButtons := make([]*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(buttons))
	seen := make(map[string]bool)
	for _, button := range buttons {
		if button.ID == "" || button.Text == "" {
			return SendResult{}, errors.New("id e text de cada botao sao obrigatorios")
		}
		if seen[button.ID] {
			return SendResult{}, errors.New("ids de botoes devem ser unicos")
		}
		seen[button.ID] = true
		params, _ := json.Marshal(map[string]string{"display_text": button.Text, "id": button.ID})
		nativeButtons = append(nativeButtons, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{Name: proto.String("quick_reply"), ButtonParamsJSON: proto.String(string(params))})
	}
	return m.send(ctx, sessionID, to, quickReplyMessage(text, footer, nativeButtons))
}

func quickReplyMessage(text, footer string, nativeButtons []*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton) *waE2E.Message {
	interactive := &waE2E.InteractiveMessage{
		Body:               &waE2E.InteractiveMessage_Body{Text: proto.String(text)},
		InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{Buttons: nativeButtons, MessageVersion: proto.Int32(1)}},
	}
	if footer != "" {
		interactive.Footer = &waE2E.InteractiveMessage_Footer{Text: proto.String(footer)}
	}
	return &waE2E.Message{InteractiveMessage: interactive}
}

func (m *Manager) SendURLButtons(ctx context.Context, sessionID, to, text, footer string, buttons []URLButton) (SendResult, error) {
	if len(buttons) == 0 || len(buttons) > 2 {
		return SendResult{}, errors.New("buttons deve conter de 1 a 2 URLs")
	}
	nativeButtons := make([]*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(buttons))
	for _, button := range buttons {
		if button.Text == "" || (!strings.HasPrefix(button.URL, "https://") && !strings.HasPrefix(button.URL, "http://")) {
			return SendResult{}, errors.New("cada botao exige text e URL http(s)")
		}
		params, _ := json.Marshal(map[string]string{"display_text": button.Text, "url": button.URL, "merchant_url": button.URL, "id": button.ID})
		nativeButtons = append(nativeButtons, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{Name: proto.String("cta_url"), ButtonParamsJSON: proto.String(string(params))})
	}
	interactive := &waE2E.InteractiveMessage{Body: &waE2E.InteractiveMessage_Body{Text: proto.String(text)}, InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{Buttons: nativeButtons, MessageVersion: proto.Int32(3)}}}
	if footer != "" {
		interactive.Footer = &waE2E.InteractiveMessage_Footer{Text: proto.String(footer)}
	}
	return m.send(ctx, sessionID, to, &waE2E.Message{InteractiveMessage: interactive})
}

func (m *Manager) SendList(ctx context.Context, sessionID, to, title, text, buttonText, footer string, sections []ListSection) (SendResult, error) {
	if len(sections) == 0 {
		return SendResult{}, errors.New("sections e obrigatorio")
	}
	waSections := make([]*waE2E.ListMessage_Section, 0, len(sections))
	for _, section := range sections {
		if len(section.Rows) == 0 {
			return SendResult{}, errors.New("cada secao deve conter rows")
		}
		rows := make([]*waE2E.ListMessage_Row, 0, len(section.Rows))
		for _, row := range section.Rows {
			rows = append(rows, &waE2E.ListMessage_Row{RowID: proto.String(row.ID), Title: proto.String(row.Title), Description: proto.String(row.Description)})
		}
		waSections = append(waSections, &waE2E.ListMessage_Section{Title: proto.String(section.Title), Rows: rows})
	}
	return m.send(ctx, sessionID, to, &waE2E.Message{ListMessage: &waE2E.ListMessage{Title: proto.String(title), Description: proto.String(text), ButtonText: proto.String(buttonText), FooterText: proto.String(footer), ListType: waE2E.ListMessage_SINGLE_SELECT.Enum(), Sections: waSections}})
}

func (m *Manager) SendReaction(ctx context.Context, sessionID, to, messageID, emoji string, fromMe bool) (SendResult, error) {
	if strings.TrimSpace(messageID) == "" {
		return SendResult{}, errors.New("message_id e obrigatorio")
	}
	if strings.TrimSpace(emoji) == "" {
		return SendResult{}, errors.New("emoji e obrigatorio")
	}
	rt, ok := m.runtime(sessionID)
	if !ok {
		return SendResult{}, appstore.ErrNotFound
	}
	if !digitsOnly.MatchString(to) {
		return SendResult{}, errors.New("to deve conter somente DDI+DDD+numero, sem simbolos")
	}
	chat := types.NewJID(to, types.DefaultUserServer)
	sender := chat
	if fromMe {
		sender = types.EmptyJID
	}
	return m.send(ctx, sessionID, to, rt.client.BuildReaction(chat, sender, types.MessageID(messageID), emoji))
}

func (m *Manager) send(ctx context.Context, sessionID, to string, message *waE2E.Message) (SendResult, error) {
	rt, ok := m.runtime(sessionID)
	if !ok {
		return SendResult{}, appstore.ErrNotFound
	}
	if !digitsOnly.MatchString(to) {
		return SendResult{}, errors.New("to deve conter somente DDI+DDD+numero, sem simbolos")
	}
	if !rt.client.IsConnected() || !rt.client.IsLoggedIn() {
		return SendResult{}, errors.New("sessao nao esta conectada")
	}
	var response whatsmeow.SendResponse
	var err error
	if message.GetInteractiveMessage() != nil && message.GetInteractiveMessage().GetNativeFlowMessage() != nil {
		nodes := []waBinary.Node{nativeFlowBizNode()}
		response, err = rt.client.SendMessage(ctx, types.NewJID(to, types.DefaultUserServer), message, whatsmeow.SendRequestExtra{AdditionalNodes: &nodes})
	} else {
		response, err = rt.client.SendMessage(ctx, types.NewJID(to, types.DefaultUserServer), message)
	}
	if err != nil {
		return SendResult{}, err
	}
	result := SendResult{ID: string(response.ID), Timestamp: response.Timestamp.UTC(), State: "accepted_by_whatsapp_server"}
	m.publish(sessionID, "message.sent", map[string]any{"message_id": result.ID, "to": to, "timestamp": result.Timestamp})
	return result, nil
}

// nativeFlowBizNode advertises the interactive payload in the message stanza.
// Without it, WhatsApp may accept the protobuf but omit the bubble on clients.
func nativeFlowBizNode() waBinary.Node {
	return waBinary.Node{
		Tag: "biz",
		Attrs: waBinary.Attrs{
			"actual_actors":   "2",
			"host_storage":    "2",
			"privacy_mode_ts": strconv.FormatInt(time.Now().Unix(), 10),
		},
		Content: []waBinary.Node{
			{
				Tag:   "interactive",
				Attrs: waBinary.Attrs{"type": "native_flow", "v": "1"},
				Content: []waBinary.Node{
					{Tag: "native_flow", Attrs: waBinary.Attrs{"v": "9", "name": "mixed"}},
				},
			},
			{Tag: "quality_control", Attrs: waBinary.Attrs{"source_type": "third_party"}},
		},
	}
}

func (m *Manager) handleEvent(sessionID string, rt *runtime, raw any) {
	ctx := context.Background()
	switch evt := raw.(type) {
	case *events.PairSuccess:
		_ = m.store.SetDeviceJID(ctx, sessionID, evt.ID.String())
		_ = m.store.SetState(ctx, sessionID, "paired", "")
	case *events.Connected:
		_ = m.store.SetState(ctx, sessionID, "connected", "")
		m.publish(sessionID, "session.connected", map[string]any{"device_jid": safeJID(rt.client)})
	case *events.Disconnected:
		_ = m.store.SetState(ctx, sessionID, "temporary_failure", "conexao interrompida; reconexao automatica habilitada")
		m.publish(sessionID, "session.disconnected", map[string]any{"permanent": false})
	case *events.LoggedOut:
		_ = m.store.SetState(ctx, sessionID, "revoked", evt.Reason.String())
		m.publish(sessionID, "session.logged_out", map[string]any{"reason": evt.Reason.String()})
	case *events.Message:
		m.handleMessage(sessionID, rt, evt)
	case *events.Receipt:
		eventType := ""
		if evt.Type == types.ReceiptTypeDelivered {
			eventType = "message.delivered"
		}
		if evt.Type == types.ReceiptTypeRead || evt.Type == types.ReceiptTypeReadSelf {
			eventType = "message.read"
		}
		if eventType != "" {
			for _, id := range evt.MessageIDs {
				status := "delivered"
				if eventType == "message.read" {
					status = "read"
				}
				if err := m.store.UpdateMessageReceipt(ctx, sessionID, id, status, evt.Timestamp.UTC()); err != nil {
					m.logger.Warn("falha ao atualizar recibo da mensagem", "session_id", sessionID, "message_id", id, "error", err)
				}
				m.publish(sessionID, eventType, map[string]any{"message_id": id, "timestamp": evt.Timestamp.UTC()})
			}
		}
	}
}

func safeJID(client *whatsmeow.Client) string {
	if client.Store.ID == nil {
		return ""
	}
	return client.Store.ID.String()
}

func (m *Manager) handleMessage(sessionID string, rt *runtime, evt *events.Message) {
	// Protocol updates are not chat messages and must not open inbox threads.
	// Outgoing messages must not be reported as incoming messages.
	if !isIncomingChatEvent(evt) {
		return
	}
	sender := webhookSender(context.Background(), rt.client, evt.Info)
	data := map[string]any{
		"message_id": evt.Info.ID,
		"from":       sender.String(),
		"chat":       evt.Info.Chat.String(),
		"timestamp":  evt.Info.Timestamp.UTC(),
		"sender_jid": evt.Info.Sender.String(),
	}
	if !evt.Info.SenderAlt.IsEmpty() {
		data["sender_alt"] = evt.Info.SenderAlt.String()
	}
	if image := evt.Message.GetImageMessage(); image != nil {
		m.handleIncomingImage(sessionID, rt, image, data)
		return
	}
	if text := messageText(evt.Message); text != "" {
		data["text"] = text
	}
	if reaction := messageReaction(context.Background(), rt.client, evt); reaction != nil {
		data["target_message_id"] = reaction.GetKey().GetID()
		data["emoji"] = reaction.GetText()
		data["removed"] = reaction.GetText() == ""
		m.publish(sessionID, "message.reaction", data)
		return
	}
	if evt.Message.GetEncReactionMessage() != nil {
		m.logger.Warn("reacao criptografada nao pode ser decifrada", "session_id", sessionID, "message_id", evt.Info.ID)
		return
	}
	if id, kind := selectedID(evt.Message); id != "" {
		data["button_id"] = id
		if text := selectedButtonText(evt.Message); text != "" {
			data["button_text"] = text
		}
		data["interaction_type"] = kind
		m.publish(sessionID, "message.button_clicked", data)
		return
	}
	m.publish(sessionID, "message.received", data)
}

func isIncomingChatEvent(evt *events.Message) bool {
	return evt != nil && !evt.Info.IsFromMe && evt.Message != nil && evt.Message.GetProtocolMessage() == nil
}

func messageReaction(ctx context.Context, client *whatsmeow.Client, evt *events.Message) *waE2E.ReactionMessage {
	if evt == nil || evt.Message == nil {
		return nil
	}
	if reaction := evt.Message.GetReactionMessage(); reaction != nil {
		return reaction
	}
	if evt.Message.GetEncReactionMessage() != nil && client != nil {
		reaction, err := client.DecryptReaction(ctx, evt)
		if err == nil {
			return reaction
		}
	}
	return nil
}

func webhookSender(ctx context.Context, client *whatsmeow.Client, info types.MessageInfo) types.JID {
	// WhatsApp may address new direct conversations using an opaque LID
	// (for example 214...@lid). In message events, whatsmeow exposes the
	// corresponding phone-number JID in SenderAlt. Webhook consumers need
	// the PN JID to identify contacts consistently across conversations.
	if info.Sender.Server == types.HiddenUserServer &&
		!info.SenderAlt.IsEmpty() &&
		info.SenderAlt.Server != types.HiddenUserServer {
		return info.SenderAlt.ToNonAD()
	}
	if info.Sender.Server == types.HiddenUserServer && client != nil && client.Store != nil {
		if alternative, err := client.Store.GetAltJID(ctx, info.Sender); err == nil &&
			!alternative.IsEmpty() && alternative.Server != types.HiddenUserServer {
			return alternative.ToNonAD()
		}
	}
	return info.Sender.ToNonAD()
}

func messageText(message *waE2E.Message) string {
	if message == nil {
		return ""
	}
	if message.GetConversation() != "" {
		return message.GetConversation()
	}
	return message.GetExtendedTextMessage().GetText()
}

func selectedID(message *waE2E.Message) (string, string) {
	if message == nil {
		return "", ""
	}
	buttonResponse := message.GetButtonsResponseMessage()
	if id := strings.TrimSpace(buttonResponse.GetSelectedButtonID()); id != "" {
		return id, "legacy_button"
	}
	if text := strings.TrimSpace(buttonResponse.GetSelectedDisplayText()); text != "" {
		return text, "legacy_button"
	}
	templateResponse := message.GetTemplateButtonReplyMessage()
	if id := strings.TrimSpace(templateResponse.GetSelectedID()); id != "" {
		return id, "template_button"
	}
	if text := strings.TrimSpace(templateResponse.GetSelectedDisplayText()); text != "" {
		return text, "template_button"
	}
	if id := message.GetListResponseMessage().GetSingleSelectReply().GetSelectedRowID(); id != "" {
		return id, "list"
	}
	flow := message.GetInteractiveResponseMessage().GetNativeFlowResponseMessage()
	if flow == nil {
		return "", ""
	}
	var params map[string]any
	if json.Unmarshal([]byte(flow.GetParamsJSON()), &params) != nil {
		return "", ""
	}
	for _, key := range []string{"id", "button_id", "selected_id", "selectedId"} {
		if value, ok := params[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), flow.GetName()
		}
	}
	for _, key := range []string{"display_text", "displayText", "title", "text"} {
		if value, ok := params[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), flow.GetName()
		}
	}
	return "", ""
}

func selectedButtonText(message *waE2E.Message) string {
	if message == nil {
		return ""
	}
	if text := strings.TrimSpace(message.GetButtonsResponseMessage().GetSelectedDisplayText()); text != "" {
		return text
	}
	if text := strings.TrimSpace(message.GetTemplateButtonReplyMessage().GetSelectedDisplayText()); text != "" {
		return text
	}
	if text := strings.TrimSpace(message.GetListResponseMessage().GetTitle()); text != "" {
		return text
	}
	flow := message.GetInteractiveResponseMessage().GetNativeFlowResponseMessage()
	if flow == nil {
		return ""
	}
	var params map[string]any
	if json.Unmarshal([]byte(flow.GetParamsJSON()), &params) != nil {
		return ""
	}
	for _, key := range []string{"display_text", "displayText", "title", "text"} {
		if value, ok := params[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func (m *Manager) publish(sessionID, eventType string, data map[string]any) {
	eventID := "evt_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	payload := map[string]any{"event_id": eventID, "type": eventType, "timestamp": time.Now().UTC(), "session_id": sessionID, "data": data}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	item, err := m.store.GetSession(context.Background(), sessionID)
	if err != nil {
		m.logger.Error("falha ao carregar sessao do evento", "event_id", eventID, "error", err)
		return
	}
	if err := m.store.SaveEvent(context.Background(), eventID, sessionID, eventType, body, item.WebhookURL); err != nil {
		m.logger.Error("falha ao persistir evento", "event_id", eventID, "error", err)
		return
	}
	m.dispatcher.Wake()
}

func (m *Manager) Close() {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, rt := range m.runtimes {
		rt.client.Disconnect()
	}
}
