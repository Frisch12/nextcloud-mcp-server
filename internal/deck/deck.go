package deck

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strconv"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"nextcloud-mcp-go/internal/nextcloud"
)

const deckAPI = "/apps/deck/api/v1.0"

type service struct {
	reg *nextcloud.Registry
}

// atoiArg converts a numeric tool argument. Deck's API rejects or silently
// ignores numbers sent as JSON strings, so every numeric field goes through
// this before it is put into a request body.
func atoiArg(v string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(v))
}

// parseStringList splits a comma-separated tool argument, dropping empty
// entries so that trailing commas and stray whitespace are harmless.
func parseStringList(v string) []string {
	out := []string{}
	for part := range strings.SplitSeq(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parseIntList is parseStringList for numeric IDs. Deck rejects IDs sent as
// JSON strings, so they have to arrive as numbers.
func parseIntList(v string) ([]int, error) {
	out := []int{}
	for _, part := range parseStringList(v) {
		n, err := atoiArg(part)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// cardPath builds the REST path of a card. Deck's card routes carry the board
// and the stack, not just the card ID.
func cardPath(board, stack, card string) string {
	return fmt.Sprintf("%s/boards/%s/stacks/%s/cards/%s", deckAPI, board, stack, card)
}

// apiErr turns a failed Deck response into an error. The body is truncated:
// Deck answers some failures with a full HTML error page, and a bulk report
// carrying twenty of those would be unreadable.
func apiErr(status int, data []byte) error {
	msg := strings.TrimSpace(string(data))
	if r := []rune(msg); len(r) > 160 {
		msg = string(r[:160]) + "…"
	}
	if msg == "" {
		return fmt.Errorf("HTTP %d", status)
	}
	return fmt.Errorf("HTTP %d: %s", status, msg)
}

// ── Boards ──

func (s *service) listBoards(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, status, err := nc.DoJSON("GET", deckAPI+"/boards", nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var boards []map[string]any
	json.Unmarshal(data, &boards)
	compact := []map[string]any{}
	for _, b := range boards {
		// Deleting a board only moves it to the trash (deletedAt is set). It
		// stays in the API listing but every access answers 403, so hide it.
		if deletedAt, ok := b["deletedAt"].(float64); ok && deletedAt > 0 {
			continue
		}
		compact = append(compact, map[string]any{"id": b["id"], "title": b["title"], "color": b["color"], "archived": b["archived"]})
	}
	out, _ := json.MarshalIndent(compact, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) getBoard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	data, status, err := nc.DoJSON("GET", deckAPI+"/boards/"+boardID, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var board map[string]any
	json.Unmarshal(data, &board)
	out, _ := json.MarshalIndent(board, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) createBoard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]string{"title": req.GetString("title", ""), "color": req.GetString("color", "")}
	data, status, err := nc.DoJSON("POST", deckAPI+"/boards", body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var board map[string]any
	json.Unmarshal(data, &board)
	out, _ := json.MarshalIndent(board, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) deleteBoard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	_, status, err := nc.DoJSON("DELETE", deckAPI+"/boards/"+boardID, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting board", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Board %s moved to trash (Deck keeps deleted boards recoverable)", boardID)), nil
}

// ── Stacks ──

func (s *service) listStacks(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	boardID := req.GetString("board_id", "")
	data, status, err := nc.DoJSON("GET", deckAPI+"/boards/"+boardID+"/stacks", nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var stacks []map[string]any
	json.Unmarshal(data, &stacks)
	if stacks == nil {
		stacks = []map[string]any{}
	}
	for _, st := range stacks {
		cards, ok := st["cards"].([]any)
		if !ok {
			continue
		}
		for _, c := range cards {
			if card, ok := c.(map[string]any); ok {
				truncateDescription(card)
			}
		}
	}
	out, _ := json.MarshalIndent(stacks, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// maxInlineDescription caps card descriptions in list responses. A single board
// listing otherwise returns many pages of prose; use nc_deck_get_card for the
// full text.
const maxInlineDescription = 500

func truncateDescription(card map[string]any) {
	desc, ok := card["description"].(string)
	if !ok {
		return
	}
	runes := []rune(desc)
	if len(runes) <= maxInlineDescription {
		return
	}
	card["description"] = string(runes[:maxInlineDescription]) +
		fmt.Sprintf("… [truncated, %d chars total — use nc_deck_get_card for the full text]", len(runes))
}

func (s *service) getStack(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/boards/%s/stacks/%s", deckAPI, req.GetString("board_id", ""), req.GetString("stack_id", ""))
	data, status, err := nc.DoJSON("GET", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var stack map[string]any
	json.Unmarshal(data, &stack)
	out, _ := json.MarshalIndent(stack, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) createStack(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	// The Deck API has no default for order on stack creation and rejects the
	// request with an empty 400 when it is missing.
	body := map[string]any{"title": req.GetString("title", ""), "order": 999}
	if o := req.GetString("order", ""); o != "" {
		body["order"] = o
	}
	data, status, err := nc.DoJSON("POST", deckAPI+"/boards/"+req.GetString("board_id", "")+"/stacks", body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var stack map[string]any
	json.Unmarshal(data, &stack)
	out, _ := json.MarshalIndent(stack, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) updateStack(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{}
	if v := req.GetString("title", ""); v != "" {
		body["title"] = v
	}
	if v := req.GetString("order", ""); v != "" {
		body["order"] = v
	}
	path := fmt.Sprintf("%s/boards/%s/stacks/%s", deckAPI, req.GetString("board_id", ""), req.GetString("stack_id", ""))
	data, status, err := nc.DoJSON("PUT", path, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var stack map[string]any
	json.Unmarshal(data, &stack)
	out, _ := json.MarshalIndent(stack, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) deleteStack(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/boards/%s/stacks/%s", deckAPI, req.GetString("board_id", ""), req.GetString("stack_id", ""))
	_, status, err := nc.DoJSON("DELETE", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting stack", status)), nil
	}
	return mcp.NewToolResultText("Stack deleted"), nil
}

// ── Cards ──

func (s *service) listCards(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/boards/%s/stacks/%s", deckAPI, req.GetString("board_id", ""), req.GetString("stack_id", ""))
	data, status, err := nc.DoJSON("GET", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var stack map[string]any
	json.Unmarshal(data, &stack)
	cards, ok := stack["cards"].([]any)
	if !ok {
		cards = []any{}
	}
	for _, c := range cards {
		if card, ok := c.(map[string]any); ok {
			truncateDescription(card)
		}
	}
	out, _ := json.MarshalIndent(cards, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) getCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/boards/%s/stacks/%s/cards/%s", deckAPI, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""))
	data, status, err := nc.DoJSON("GET", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var card map[string]any
	json.Unmarshal(data, &card)
	out, _ := json.MarshalIndent(card, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) createCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"title": req.GetString("title", ""), "type": "plain", "order": 999}
	if v := req.GetString("description", ""); v != "" {
		body["description"] = v
	}
	if v := req.GetString("duedate", ""); v != "" {
		body["duedate"] = v
	}
	if v := req.GetString("startdate", ""); v != "" {
		body["startdate"] = v
	}
	if v := req.GetString("color", ""); v != "" {
		body["color"] = v
	}
	// Deck applies labels and assignees during creation, which saves a round of
	// assignLabel/assignUser calls per card.
	if v := req.GetString("labels", ""); v != "" {
		labels, err := parseIntList(v)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("labels must be a comma-separated list of label IDs: %v", err)), nil
		}
		body["labels"] = labels
	}
	if v := req.GetString("users", ""); v != "" {
		body["users"] = parseStringList(v)
	}
	if v := req.GetString("order", ""); v != "" {
		order, err := atoiArg(v)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("order must be numeric: %v", err)), nil
		}
		body["order"] = order
	}
	path := fmt.Sprintf("%s/boards/%s/stacks/%s/cards", deckAPI, req.GetString("board_id", ""), req.GetString("stack_id", ""))
	data, status, err := nc.DoJSON("POST", path, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var card map[string]any
	json.Unmarshal(data, &card)
	out, _ := json.MarshalIndent(card, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// cardChanges collects the card fields the caller wants changed. Only the keys
// that are present are written; everything else is carried over from the stored
// card by patchCard.
func cardChanges(req mcp.CallToolRequest, fields ...string) (map[string]any, error) {
	changes := map[string]any{}
	for _, f := range fields {
		v := req.GetString(f, "")
		if v == "" {
			continue
		}
		if f == "order" {
			order, err := atoiArg(v)
			if err != nil {
				return nil, fmt.Errorf("order must be numeric: %v", err)
			}
			changes[f] = order
			continue
		}
		changes[f] = v
	}
	return changes, nil
}

// patchCard merges changes into a stored card. The Deck API requires title,
// type, and owner on every card PUT and answers an empty 400 otherwise, so the
// current card is fetched first and the changes are merged into it.
func patchCard(nc *nextcloud.Client, board, stack, card string, changes map[string]any) ([]byte, error) {
	path := cardPath(board, stack, card)
	data, status, err := nc.DoJSON("GET", path, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("fetching card: %w", apiErr(status, data))
	}
	var current map[string]any
	if err := json.Unmarshal(data, &current); err != nil {
		return nil, fmt.Errorf("parse card: %v", err)
	}

	owner := current["owner"]
	if m, ok := owner.(map[string]any); ok {
		owner = m["uid"]
	}
	cardType, _ := current["type"].(string)
	if cardType == "" {
		cardType = "plain"
	}

	body := map[string]any{
		"title":       current["title"],
		"type":        cardType,
		"owner":       owner,
		"description": current["description"],
		"order":       current["order"],
		"duedate":     current["duedate"],
		"startdate":   current["startdate"],
	}
	maps.Copy(body, changes)

	data, status, err = nc.DoJSON("PUT", path, body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiErr(status, data)
	}
	return data, nil
}

func (s *service) updateCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	changes, err := cardChanges(req, "title", "description", "duedate", "startdate", "order")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, err := patchCard(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), changes)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var card map[string]any
	json.Unmarshal(data, &card)
	out, _ := json.MarshalIndent(card, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// removeCard deletes a single card.
func removeCard(nc *nextcloud.Client, board, stack, card string) error {
	data, status, err := nc.DoJSON("DELETE", cardPath(board, stack, card), nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return apiErr(status, data)
	}
	return nil
}

// cardVerb drives the card sub-routes that all look the same: a PUT on
// .../cards/{id}/{verb} with an optional body. Covers archive, unarchive and
// the label/user assignments.
func cardVerb(nc *nextcloud.Client, board, stack, card, verb string, body map[string]any) error {
	data, status, err := nc.DoJSON("PUT", cardPath(board, stack, card)+"/"+verb, body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return apiErr(status, data)
	}
	return nil
}

func (s *service) deleteCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := removeCard(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", "")); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Card deleted"), nil
}

func (s *service) archiveCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := cardVerb(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), "archive", nil); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Card archived"), nil
}

func (s *service) unarchiveCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := cardVerb(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), "unarchive", nil); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Card unarchived"), nil
}

// markCardDone toggles a card's completion flag. The REST API cannot do this:
// CardApiController::update() has no done parameter, so the flag is only
// reachable through Deck's internal routes (CardController::done/undone), which
// take the card ID alone — no board or stack in the path. cardID must already
// be known to be numeric: it lands in the path of an authenticated request.
func markCardDone(nc *nextcloud.Client, cardID string, done bool) ([]byte, error) {
	action := "undone"
	if done {
		action = "done"
	}
	data, status, err := nc.DoAppJSON("PUT", fmt.Sprintf("/index.php/apps/deck/cards/%s/%s", cardID, action), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiErr(status, data)
	}
	return data, nil
}

func (s *service) setCardDone(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	cardID, err := atoiArg(req.GetString("card_id", ""))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("card_id must be numeric: %v", err)), nil
	}
	done, ok := req.GetArguments()["done"].(bool)
	if !ok {
		return mcp.NewToolResultError("done is required and must be a boolean"), nil
	}

	data, err := markCardDone(nc, strconv.Itoa(cardID), done)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var card map[string]any
	if err := json.Unmarshal(data, &card); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("parse card: %v", err)), nil
	}
	out, _ := json.MarshalIndent(card, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// moveCard moves a card into targetStack. Deck's reorder handler takes
// $stackId, and Nextcloud's dispatcher lets the URL segment win over the request
// body. Putting the *source* stack in the path therefore answers 200 while the
// card never leaves it. The target stack has to go into the path; the body
// repeats it for older versions that read it from there.
func moveCard(nc *nextcloud.Client, board, card string, targetStack, order int) ([]byte, error) {
	body := map[string]any{"stackId": targetStack, "order": order}
	path := fmt.Sprintf("%s/boards/%s/stacks/%d/cards/%s/reorder", deckAPI, board, targetStack, card)
	data, status, err := nc.DoJSON("PUT", path, body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, apiErr(status, data)
	}
	return data, nil
}

func (s *service) reorderCard(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	targetStack, err := atoiArg(req.GetString("target_stack_id", ""))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("target_stack_id must be numeric: %v", err)), nil
	}
	order, err := atoiArg(req.GetString("order", "0"))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("order must be numeric: %v", err)), nil
	}
	data, err := moveCard(nc, req.GetString("board_id", ""), req.GetString("card_id", ""), targetStack, order)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	// The response carries the cards whose order changed — return it so the
	// caller can see the move actually happened.
	var result any
	json.Unmarshal(data, &result)
	out, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

// ── Labels ──

func (s *service) listLabels(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	data, status, err := nc.DoJSON("GET", deckAPI+"/boards/"+req.GetString("board_id", ""), nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var board map[string]any
	json.Unmarshal(data, &board)
	labels, _ := board["labels"]
	out, _ := json.MarshalIndent(labels, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) createLabel(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]string{"title": req.GetString("title", ""), "color": req.GetString("color", "")}
	data, status, err := nc.DoJSON("POST", deckAPI+"/boards/"+req.GetString("board_id", "")+"/labels", body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var label map[string]any
	json.Unmarshal(data, &label)
	out, _ := json.MarshalIndent(label, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) updateLabel(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{}
	if v := req.GetString("title", ""); v != "" {
		body["title"] = v
	}
	if v := req.GetString("color", ""); v != "" {
		body["color"] = v
	}
	path := fmt.Sprintf("%s/boards/%s/labels/%s", deckAPI, req.GetString("board_id", ""), req.GetString("label_id", ""))
	data, status, err := nc.DoJSON("PUT", path, body)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	var label map[string]any
	json.Unmarshal(data, &label)
	out, _ := json.MarshalIndent(label, "", "  ")
	return mcp.NewToolResultText(string(out)), nil
}

func (s *service) deleteLabel(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/boards/%s/labels/%s", deckAPI, req.GetString("board_id", ""), req.GetString("label_id", ""))
	_, status, err := nc.DoJSON("DELETE", path, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting label", status)), nil
	}
	return mcp.NewToolResultText("Label deleted"), nil
}

// ── Label & User Assignments ──

func (s *service) assignLabel(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"labelId": req.GetString("label_id", "")}
	if err := cardVerb(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), "assignLabel", body); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Label assigned"), nil
}

func (s *service) removeLabel(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"labelId": req.GetString("label_id", "")}
	if err := cardVerb(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), "removeLabel", body); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Label removed"), nil
}

func (s *service) assignUser(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"userId": req.GetString("user_id", "")}
	if err := cardVerb(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), "assignUser", body); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("User assigned"), nil
}

func (s *service) unassignUser(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := map[string]any{"userId": req.GetString("user_id", "")}
	if err := cardVerb(nc, req.GetString("board_id", ""), req.GetString("stack_id", ""), req.GetString("card_id", ""), "unassignUser", body); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("User unassigned"), nil
}

func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))

	return []server.ServerTool{

		// ── Boards ──

		{
			Tool: mcp.NewTool("nc_deck_list_boards",
				mcp.WithDescription("List all Deck boards"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				ip,
			),
			Handler: s.listBoards,
		},
		{
			Tool: mcp.NewTool("nc_deck_get_board",
				mcp.WithDescription("Get details of a Deck board"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				ip,
			),
			Handler: s.getBoard,
		},
		{
			Tool: mcp.NewTool("nc_deck_create_board",
				mcp.WithDescription("Create a new Deck board"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("title", mcp.Description("Board title"), mcp.Required()),
				mcp.WithString("color", mcp.Description("Hex color without # (e.g. FF0000)"), mcp.Required()),
				ip,
			),
			Handler: s.createBoard,
		},
		{
			Tool: mcp.NewTool("nc_deck_delete_board",
				mcp.WithDescription("Delete a Deck board"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteBoard,
		},

		// ── Stacks ──

		{
			Tool: mcp.NewTool("nc_deck_list_stacks",
				mcp.WithDescription("List all stacks in a Deck board"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				ip,
			),
			Handler: s.listStacks,
		},
		{
			Tool: mcp.NewTool("nc_deck_get_stack",
				mcp.WithDescription("Get details of a specific stack"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				ip,
			),
			Handler: s.getStack,
		},
		{
			Tool: mcp.NewTool("nc_deck_create_stack",
				mcp.WithDescription("Create a new stack in a Deck board"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("Stack title"), mcp.Required()),
				mcp.WithString("order", mcp.Description("Sort order (number)")),
				ip,
			),
			Handler: s.createStack,
		},
		{
			Tool: mcp.NewTool("nc_deck_update_stack",
				mcp.WithDescription("Update a stack's title or order"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("New title")),
				mcp.WithString("order", mcp.Description("New sort order")),
				ip,
			),
			Handler: s.updateStack,
		},
		{
			Tool: mcp.NewTool("nc_deck_delete_stack",
				mcp.WithDescription("Delete a stack from a board"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteStack,
		},

		// ── Cards ──

		{
			Tool: mcp.NewTool("nc_deck_list_cards",
				mcp.WithDescription("List all cards in a stack"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				ip,
			),
			Handler: s.listCards,
		},
		{
			Tool: mcp.NewTool("nc_deck_get_card",
				mcp.WithDescription("Get details of a specific card"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				ip,
			),
			Handler: s.getCard,
		},
		{
			Tool: mcp.NewTool("nc_deck_create_card",
				mcp.WithDescription("Create a new card in a stack"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("Card title"), mcp.Required()),
				mcp.WithString("description", mcp.Description("Card description (markdown)")),
				mcp.WithString("duedate", mcp.Description("Due date (ISO-8601)")),
				mcp.WithString("startdate", mcp.Description("Start date (ISO-8601)")),
				mcp.WithString("color", mcp.Description("Hex color without # (e.g. 31CC7C)")),
				mcp.WithString("labels", mcp.Description("Comma-separated label IDs (from nc_deck_list_labels) to attach right away")),
				mcp.WithString("users", mcp.Description("Comma-separated user IDs to assign right away")),
				mcp.WithString("order", mcp.Description("Sort order")),
				ip,
			),
			Handler: s.createCard,
		},
		{
			Tool: mcp.NewTool("nc_deck_update_card",
				mcp.WithDescription("Update a card's properties (partial update: fetches the current card and merges the given fields). The done flag is not part of this API — use nc_deck_set_card_done"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("New title")),
				mcp.WithString("description", mcp.Description("New description")),
				mcp.WithString("duedate", mcp.Description("New due date (ISO-8601)")),
				mcp.WithString("startdate", mcp.Description("New start date (ISO-8601)")),
				mcp.WithString("order", mcp.Description("New sort order")),
				ip,
			),
			Handler: s.updateCard,
		},
		{
			Tool: mcp.NewTool("nc_deck_delete_card",
				mcp.WithDescription("Delete a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteCard,
		},
		{
			Tool: mcp.NewTool("nc_deck_archive_card",
				mcp.WithDescription("Archive a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				ip,
			),
			Handler: s.archiveCard,
		},
		{
			Tool: mcp.NewTool("nc_deck_unarchive_card",
				mcp.WithDescription("Unarchive a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				ip,
			),
			Handler: s.unarchiveCard,
		},
		{
			Tool: mcp.NewTool("nc_deck_set_card_done",
				mcp.WithDescription("Mark a card as done or undone. Needs only the card ID — Deck's completion flag lives on a route that takes no board or stack"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithBoolean("done", mcp.Description("true marks the card done, false clears the flag"), mcp.Required()),
				ip,
			),
			Handler: s.setCardDone,
		},
		{
			Tool: mcp.NewTool("nc_deck_reorder_card",
				mcp.WithDescription("Move a card to a different stack or position"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Current stack ID"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("target_stack_id", mcp.Description("Target stack ID"), mcp.Required()),
				mcp.WithString("order", mcp.Description("New position order"), mcp.Required()),
				ip,
			),
			Handler: s.reorderCard,
		},

		// ── Comments & Attachments ──

		{
			Tool: mcp.NewTool("nc_deck_card_comments",
				mcp.WithDescription("Read or manage the comments of a card. action 'list' (optional limit/offset), 'create' (message), 'update' (comment_id, message), 'delete' (comment_id)"),
				mcp.WithReadOnlyHintAnnotation(false),
				// Annotations cannot vary per action, and one of them deletes.
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("'list', 'create', 'update', or 'delete'"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("message", mcp.Description("Comment text (for create and update)")),
				mcp.WithString("comment_id", mcp.Description("Comment ID (for update and delete)")),
				mcp.WithString("parent_id", mcp.Description("Comment ID to reply to (for create)")),
				mcp.WithString("limit", mcp.Description("Max comments to return (for list, default 20)")),
				mcp.WithString("offset", mcp.Description("Offset into the comment list (for list)")),
				ip,
			),
			Handler: s.cardComments,
		},
		{
			Tool: mcp.NewTool("nc_deck_card_attachments",
				mcp.WithDescription("Read or manage the attachments of a card. action 'list', 'upload' (filename, content), 'download' (attachment_id), 'delete' (attachment_id)"),
				mcp.WithReadOnlyHintAnnotation(false),
				// Annotations cannot vary per action, and one of them deletes.
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("'list', 'upload', 'download', or 'delete'"), mcp.Required()),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("filename", mcp.Description("File name (for upload)")),
				mcp.WithString("content", mcp.Description("File content (for upload; text, or base64 with content_type ending in ';base64')")),
				mcp.WithString("content_type", mcp.Description("MIME type of the upload. Add ';base64' suffix for binary content")),
				mcp.WithString("attachment_id", mcp.Description("Attachment ID (for download and delete, from action 'list')")),
				mcp.WithString("attachment_type", mcp.Description("Attachment type from the listing: 'deck_file' (default) or 'file' for attachments stored in the Files app")),
				ip,
			),
			Handler: s.cardAttachments,
		},

		// ── Labels ──

		{
			Tool: mcp.NewTool("nc_deck_list_labels",
				mcp.WithDescription("List all labels in a board"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				ip,
			),
			Handler: s.listLabels,
		},
		{
			Tool: mcp.NewTool("nc_deck_create_label",
				mcp.WithDescription("Create a new label in a board"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("Label title"), mcp.Required()),
				mcp.WithString("color", mcp.Description("Hex color without # (e.g. 31CC7C)"), mcp.Required()),
				ip,
			),
			Handler: s.createLabel,
		},
		{
			Tool: mcp.NewTool("nc_deck_update_label",
				mcp.WithDescription("Update a label's title or color"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("label_id", mcp.Description("Label ID (from nc_deck_list_labels)"), mcp.Required()),
				mcp.WithString("title", mcp.Description("New title")),
				mcp.WithString("color", mcp.Description("New hex color without #")),
				ip,
			),
			Handler: s.updateLabel,
		},
		{
			Tool: mcp.NewTool("nc_deck_delete_label",
				mcp.WithDescription("Delete a label from a board"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("label_id", mcp.Description("Label ID (from nc_deck_list_labels)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteLabel,
		},

		// ── Label & User Assignments ──

		{
			Tool: mcp.NewTool("nc_deck_assign_label",
				mcp.WithDescription("Assign a label to a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("label_id", mcp.Description("Label ID (from nc_deck_list_labels)"), mcp.Required()),
				ip,
			),
			Handler: s.assignLabel,
		},
		{
			Tool: mcp.NewTool("nc_deck_remove_label",
				mcp.WithDescription("Remove a label from a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("label_id", mcp.Description("Label ID (from nc_deck_list_labels)"), mcp.Required()),
				ip,
			),
			Handler: s.removeLabel,
		},
		{
			Tool: mcp.NewTool("nc_deck_assign_user",
				mcp.WithDescription("Assign a user to a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("user_id", mcp.Description("User ID to assign"), mcp.Required()),
				ip,
			),
			Handler: s.assignUser,
		},
		{
			Tool: mcp.NewTool("nc_deck_unassign_user",
				mcp.WithDescription("Unassign a user from a card"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("board_id", mcp.Description("Board ID (from nc_deck_list_boards)"), mcp.Required()),
				mcp.WithString("stack_id", mcp.Description("Stack ID (from nc_deck_list_stacks)"), mcp.Required()),
				mcp.WithString("card_id", mcp.Description("Card ID (from nc_deck_list_cards)"), mcp.Required()),
				mcp.WithString("user_id", mcp.Description("User ID to unassign"), mcp.Required()),
				ip,
			),
			Handler: s.unassignUser,
		},

		// ── Bulk ──

		{
			Tool: mcp.NewTool("nc_deck_bulk_cards",
				mcp.WithDescription("Run one action over many cards in a single call — the server loops over the IDs. Best effort: a card that fails does not stop the rest, and the result names the ones that failed"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("action", mcp.Description("What to do with every listed card"), mcp.Required(),
					mcp.Enum("done", "undone", "archive", "unarchive", "delete", "move", "update", "assign_label", "remove_label", "assign_user", "unassign_user")),
				mcp.WithArray("card_ids", mcp.WithStringItems(), mcp.Description("Card IDs (from nc_deck_list_cards); a comma-separated string is also accepted. At most 100 per call"), mcp.Required()),
				mcp.WithString("board_id", mcp.Description("Board ID — required for every action except done/undone")),
				mcp.WithString("stack_id", mcp.Description("Stack the cards currently live in — required for every action except done/undone")),
				mcp.WithString("target_stack_id", mcp.Description("Target stack (move)")),
				mcp.WithString("order", mcp.Description("Position of the first card in the target stack (move, default 0); the others follow it")),
				mcp.WithString("description", mcp.Description("New description (update)")),
				mcp.WithString("duedate", mcp.Description("New due date, ISO-8601 (update)")),
				mcp.WithString("startdate", mcp.Description("New start date, ISO-8601 (update)")),
				mcp.WithString("label_id", mcp.Description("Label ID (assign_label, remove_label)")),
				mcp.WithString("user_id", mcp.Description("User ID (assign_user, unassign_user)")),
				ip,
			),
			Handler: s.bulkCards,
		},
	}
}
