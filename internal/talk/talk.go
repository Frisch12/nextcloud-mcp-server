package talk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/nextcloud"
)

// Talk versions its endpoints independently: conversations live on v4, the chat
// endpoints are still served under v1. Calling /chat on v4 answers OCS 998
// ("Invalid query") rather than a 404, so the mismatch is easy to miss.
const (
	talkRoomAPI = "/ocs/v2.php/apps/spreed/api/v4"
	talkChatAPI = "/ocs/v2.php/apps/spreed/api/v1"
)

type service struct {
	reg *nextcloud.Registry
}

// token returns the conversation token ready for use inside a URL path.
func token(req mcp.CallToolRequest) string {
	return url.PathEscape(req.GetString("token", ""))
}

func (s *service) listConversations(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, _, err := nc.DoOCS("GET", talkRoomAPI+"/room", nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var rooms []map[string]any
	json.Unmarshal(data, &rooms)
	compact := make([]map[string]any, len(rooms))
	for i, r := range rooms {
		compact[i] = map[string]any{
			"token":           r["token"],
			"name":            r["name"],
			"displayName":     r["displayName"],
			"type":            r["type"],
			"participantType": r["participantType"],
			"unreadMessages":  r["unreadMessages"],
		}
	}
	out, _ := json.MarshalIndent(compact, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) getConversation(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, _, err := nc.DoOCS("GET", talkRoomAPI+"/room/"+token(req), nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var room map[string]any
	json.Unmarshal(data, &room)
	out, _ := json.MarshalIndent(room, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) createConversation(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	roomType := 2
	fmt.Sscanf(req.GetString("room_type", ""), "%d", &roomType)
	body := map[string]any{
		"roomType": roomType,
		"roomName": req.GetString("room_name", ""),
	}
	if v := req.GetString("invite", ""); v != "" {
		body["invite"] = v
	}
	data, _, err := nc.DoOCS("POST", talkRoomAPI+"/room", body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var room map[string]any
	json.Unmarshal(data, &room)
	out, _ := json.MarshalIndent(room, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) leaveConversation(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	_, _, err = nc.DoOCS("DELETE", talkRoomAPI+"/room/"+token(req)+"/participants/self", nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Left conversation"), nil
}

func (s *service) sendMessage(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"message": req.GetString("message", "")}
	if v := req.GetString("reply_to", ""); v != "" {
		body["replyTo"] = v
	}
	data, _, err := nc.DoOCS("POST", talkChatAPI+"/chat/"+token(req), body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var msg map[string]any
	json.Unmarshal(data, &msg)
	out, _ := json.MarshalIndent(msg, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) readMessages(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	limit := req.GetString("limit", "50")
	future := req.GetString("look_into_future", "0")
	path := fmt.Sprintf("%s/chat/%s?limit=%s&lookIntoFuture=%s", talkChatAPI, token(req), url.QueryEscape(limit), url.QueryEscape(future))
	data, _, err := nc.DoOCS("GET", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var messages []map[string]any
	json.Unmarshal(data, &messages)
	compact := make([]map[string]any, len(messages))
	for i, m := range messages {
		compact[i] = map[string]any{
			"id":               m["id"],
			"actorDisplayName": m["actorDisplayName"],
			"message":          m["message"],
			"timestamp":        m["timestamp"],
			"messageType":      m["messageType"],
		}
	}
	out, _ := json.MarshalIndent(compact, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) deleteMessage(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/chat/%s/%s", talkChatAPI, token(req), url.PathEscape(req.GetString("message_id", "")))
	_, _, err = nc.DoOCS("DELETE", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Message deleted"), nil
}

func (s *service) addParticipant(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"newParticipant": req.GetString("new_participant", "")}
	path := talkRoomAPI + "/room/" + token(req) + "/participants"
	_, _, err = nc.DoOCS("POST", path, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Participant added"), nil
}

func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))

	return []server.ServerTool{
		{
			Tool: mcp.NewTool("nc_talk_list_conversations",
				mcp.WithDescription("List all Talk conversations"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				ip,
			),
			Handler: s.listConversations,
		},
		{
			Tool: mcp.NewTool("nc_talk_get_conversation",
				mcp.WithDescription("Get details of a specific conversation"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("token", mcp.Description("Conversation token (from nc_talk_list_conversations)"), mcp.Required()),
				ip,
			),
			Handler: s.getConversation,
		},
		{
			Tool: mcp.NewTool("nc_talk_create_conversation",
				mcp.WithDescription("Create a new Talk conversation"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("room_type", mcp.Description("Room type: 1=one-to-one, 2=group, 3=public"), mcp.Required()),
				mcp.WithString("room_name", mcp.Description("Room name (required for group/public)"), mcp.Required()),
				mcp.WithString("invite", mcp.Description("User ID to invite (for one-to-one)")),
				ip,
			),
			Handler: s.createConversation,
		},
		{
			Tool: mcp.NewTool("nc_talk_leave_conversation",
				mcp.WithDescription("Leave a Talk conversation"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("token", mcp.Description("Conversation token (from nc_talk_list_conversations)"), mcp.Required()),
				ip,
			),
			Handler: s.leaveConversation,
		},
		{
			Tool: mcp.NewTool("nc_talk_send_message",
				mcp.WithDescription("Send a message to a Talk conversation"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("token", mcp.Description("Conversation token (from nc_talk_list_conversations)"), mcp.Required()),
				mcp.WithString("message", mcp.Description("Message text"), mcp.Required()),
				mcp.WithString("reply_to", mcp.Description("Message ID to reply to")),
				ip,
			),
			Handler: s.sendMessage,
		},
		{
			Tool: mcp.NewTool("nc_talk_read_messages",
				mcp.WithDescription("Read messages from a Talk conversation"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("token", mcp.Description("Conversation token (from nc_talk_list_conversations)"), mcp.Required()),
				mcp.WithString("limit", mcp.Description("Max messages to return (default 50)")),
				mcp.WithString("look_into_future", mcp.Description("0=history, 1=new messages (default 0)")),
				ip,
			),
			Handler: s.readMessages,
		},
		{
			Tool: mcp.NewTool("nc_talk_delete_message",
				mcp.WithDescription("Delete a message from a conversation"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("token", mcp.Description("Conversation token (from nc_talk_list_conversations)"), mcp.Required()),
				mcp.WithString("message_id", mcp.Description("Message ID (from nc_talk_read_messages)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteMessage,
		},
		{
			Tool: mcp.NewTool("nc_talk_add_participant",
				mcp.WithDescription("Add a participant to a conversation"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("token", mcp.Description("Conversation token (from nc_talk_list_conversations)"), mcp.Required()),
				mcp.WithString("new_participant", mcp.Description("User ID to add"), mcp.Required()),
				ip,
			),
			Handler: s.addParticipant,
		},
	}
}
