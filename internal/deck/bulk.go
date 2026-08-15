package deck

import (
	"context"
	"fmt"
	"strconv"

	"github.com/mark3labs/mcp-go/mcp"

	"nextcloud-mcp-go/internal/bulk"
)

// numericArg reads an ID argument and rejects anything that is not a number: it
// lands in the path of an authenticated request, where a value carrying "/" or
// ".." would aim the call at a different endpoint.
func numericArg(req mcp.CallToolRequest, name string) (string, error) {
	n, err := atoiArg(req.GetString(name, ""))
	if err != nil {
		return "", fmt.Errorf("%s is required and must be numeric", name)
	}
	return strconv.Itoa(n), nil
}

// bulkCards runs one card action over a list of cards. Everything the action
// needs beyond the card ID is resolved before the first request: a missing
// board_id should fail the call, not every single card in it.
func (s *service) bulkCards(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	action := req.GetString("action", "")
	cardIDs, err := bulk.IntList(req, "card_ids")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	// done/undone go through Deck's internal routes, which take the card ID
	// alone. Every other action uses the REST routes, which carry board and
	// stack in the path.
	var board, stack string
	if action != "done" && action != "undone" {
		if board, err = numericArg(req, "board_id"); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if stack, err = numericArg(req, "stack_id"); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	var (
		verb        string
		body        map[string]any
		changes     map[string]any
		targetStack int
		order       int
	)
	switch action {
	case "done", "undone":
	case "archive", "unarchive":
		verb = action
	case "delete":
	case "move":
		if targetStack, err = atoiArg(req.GetString("target_stack_id", "")); err != nil {
			return mcp.NewToolResultError("target_stack_id is required and must be numeric"), nil
		}
		if order, err = atoiArg(req.GetString("order", "0")); err != nil {
			return mcp.NewToolResultError("order must be numeric"), nil
		}
	case "update":
		// title is deliberately not offered: giving every card the same title is
		// not a useful bulk edit.
		if changes, err = cardChanges(req, "description", "duedate", "startdate"); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if len(changes) == 0 {
			return mcp.NewToolResultError("update needs at least one of description, duedate, startdate"), nil
		}
	case "assign_label", "remove_label":
		labelID, err := numericArg(req, "label_id")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		verb, body = "assignLabel", map[string]any{"labelId": labelID}
		if action == "remove_label" {
			verb = "removeLabel"
		}
	case "assign_user", "unassign_user":
		userID := req.GetString("user_id", "")
		if userID == "" {
			return mcp.NewToolResultError("user_id is required"), nil
		}
		verb, body = "assignUser", map[string]any{"userId": userID}
		if action == "unassign_user" {
			verb = "unassignUser"
		}
	default:
		return mcp.NewToolResultError(fmt.Sprintf("unknown action %q", action)), nil
	}

	res := &bulk.Result{}
	for i, cardID := range cardIDs {
		var err error
		switch action {
		case "done", "undone":
			_, err = markCardDone(nc, cardID, action == "done")
		case "delete":
			err = removeCard(nc, board, stack, cardID)
		case "move":
			// Each card gets its own slot, otherwise they all land on the same
			// position and their order in the target stack is arbitrary.
			_, err = moveCard(nc, board, cardID, targetStack, order+i)
		case "update":
			_, err = patchCard(nc, board, stack, cardID, changes)
		default:
			err = cardVerb(nc, board, stack, cardID, verb, body)
		}
		if err != nil {
			res.Fail(cardID, err.Error())
			continue
		}
		res.OK(cardID)
	}
	return res.Text(action, "cards"), nil
}
