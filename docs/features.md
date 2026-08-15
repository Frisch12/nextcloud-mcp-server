# Tool Reference

Complete reference for all MCP tools exposed by the Nextcloud MCP server.
Each tool is documented with parameters, behavior, required Nextcloud apps, and permissions.

> All tools are visible at connection time — `tools/list` always returns the full set.
> No loader call and no persistent session is required.

## Table of Contents

- [Configuration](#configuration)
- [Notes](#notes)
- [Deck](#deck)
- [Talk](#talk)
- [Search](#search)
- [Calendar](#calendar)
- [Tasks](#tasks)
- [Files](#files)
- [Contacts](#contacts)

---

## Configuration

**Required apps:** None (config is local to the MCP server).
**Required permissions:** None (operates on local config file only).

Configuration tools manage the `~/.config/nextcloud-mcp/config.json` file.
They do not communicate with Nextcloud.

### nc_config_add_instance

Add or update a Nextcloud instance configuration.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `name` | string | Yes | Instance name (e.g., `home`, `work`) |
| `host` | string | Yes | Nextcloud URL (e.g., `https://cloud.example.com`) |
| `username` | string | Yes | Nextcloud username |
| `password` | string | Yes | App password |
| `insecure` | boolean | No | Skip TLS certificate verification (for self-signed certs) |

**Under the hood:** Updates the in-memory `Config.Instances` map, creates a new `Client`, and writes the config to disk with `0600` permissions. If this is the first instance, it is automatically set as the default.

### nc_config_remove_instance

Remove a Nextcloud instance configuration.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `name` | string | Yes | Instance name to remove |

**Under the hood:** Removes the instance from the map and persists to disk. If the removed instance was the default, a remaining instance is promoted to default (arbitrary selection).

### nc_config_list_instances

List all configured Nextcloud instances. The default instance is marked with `*`.

No parameters.

**Under the hood:** Reads the in-memory config and formats a text list.

### nc_config_set_default

Set the default Nextcloud instance.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `name` | string | Yes | Instance name to set as default |

**Under the hood:** Updates `Config.DefaultInstance` and persists to disk. Fails if the instance name does not exist.

---

## Notes (9 tools)

**Required app:** [Notes](https://apps.nextcloud.com/apps/notes)
**Required permissions:** Read/write access to notes for the configured user.
**API used:** REST `/apps/notes/api/v1/notes`
**Recommended app:** [Full text search](https://apps.nextcloud.com/apps/fulltextsearch) -- enables server-side content search via the `nc_search_query` tool with provider `fulltextsearch`, which is faster than `nc_notes_search` for large collections.

### nc_notes_list

List all notes with compact metadata.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `instance` | string | No | Nextcloud instance name (uses default if omitted) |

**Under the hood:** `GET /apps/notes/api/v1/notes`. Returns only `id`, `title`, `category`, `favorite`, and `modified` fields per note (strips content for compact output).

### nc_notes_get

Get a specific note by ID, including full content and ETag.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `note_id` | string | Yes | Note ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/notes/api/v1/notes/{note_id}`. Returns the full note object including `etag` (needed for `nc_notes_update`).

### nc_notes_create

Create a new note.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `title` | string | Yes | Note title |
| `content` | string | Yes | Note content (Markdown) |
| `category` | string | No | Note category (folder) |
| `favorite` | boolean | No | Mark the note as a favorite |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /apps/notes/api/v1/notes` with JSON body.

### nc_notes_update

Update an existing note with optimistic locking.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `note_id` | string | Yes | Note ID |
| `etag` | string | Yes | Current ETag (from `nc_notes_get`) for conflict detection |
| `title` | string | No | New title (omit to keep current) |
| `content` | string | No | New content (omit to keep current) |
| `category` | string | No | New category (omit to keep current) |
| `favorite` | boolean | No | Mark or unmark as favorite (omit to keep current) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/notes/api/v1/notes/{note_id}` with `If-Match` header set to the quoted ETag. Returns HTTP 412 if the note was modified by someone else since the ETag was obtained.

### nc_notes_append

Append content to an existing note.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `note_id` | string | Yes | Note ID |
| `content` | string | Yes | Content to append |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches the current note (`GET`), concatenates the new content with a `---` separator, then saves with the fetched ETag (`PUT` with `If-Match`).

### nc_notes_delete

Delete a note permanently.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `note_id` | string | Yes | Note ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /apps/notes/api/v1/notes/{note_id}`.

### nc_notes_search

Search notes by title or content (client-side filtering).

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `query` | string | Yes | Search query (case-insensitive substring match) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches ALL notes via `GET /apps/notes/api/v1/notes`, then filters in memory by checking if the query appears in the title or content. Returns `id`, `title`, and `category` for matches.

> **Note:** This downloads all notes to the MCP server for filtering. For large note collections, use `nc_search_query` with provider `notes` instead -- it runs server-side.

### nc_notes_get_attachment

Get a specific attachment from a note.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `note_id` | string | Yes | Note ID |
| `filename` | string | Yes | Attachment filename |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches the note to determine its category (needed for the attachment path), then downloads via `GET /remote.php/webdav/Notes/{category}/.attachments.{note_id}/{filename}`. Returns the file size (content is not passed through as MCP text).

### nc_notes_bulk

Update or delete many notes in a single call.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `update` or `delete` |
| `note_ids` | array\|string | Yes | Note IDs; an array or a comma-separated string. At most 100 per call |
| `category` | string | For update | New category for every note; an empty string moves them back to uncategorised |
| `favorite` | boolean | For update | Set or clear the favourite flag on every note |
| `instance` | string | No | Nextcloud instance name |

`title` and `content` are deliberately not offered: writing the same body into every note is not a bulk edit.

**Under the hood:** Loops over the IDs. `delete` issues `DELETE /apps/notes/api/v1/notes/{id}`; `update` fetches each note first to read its current etag and sends it back as `If-Match`, so a note that was changed in the meantime is reported instead of silently overwritten. Best effort: a note that fails does not stop the rest. Returns `update: 8 of 10 notes` plus one line per failure.

---

## Deck (29 tools)

**Required app:** [Deck](https://apps.nextcloud.com/apps/deck)
**Required permissions:** Board member or owner permissions (varies per operation).
**API used:** REST `/apps/deck/api/v1.0`

Deck organizes work in a Kanban-style hierarchy: **Boards** contain **Stacks** (columns), which contain **Cards**. Boards also have **Labels** that can be assigned to cards.

### Boards

#### nc_deck_list_boards

List all boards accessible to the user.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards`. Returns compact list with `id`, `title`, `color`, and `archived` status. Boards in the trash (`deletedAt` set) are filtered out -- Deck keeps returning them although every access answers HTTP 403.

#### nc_deck_get_board

Get full details of a specific board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards/{board_id}`. Returns the full board object including labels and permissions.

#### nc_deck_create_board

Create a new board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `title` | string | Yes | Board title |
| `color` | string | Yes | Hex color without `#` (e.g., `FF0000`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /apps/deck/api/v1.0/boards`.

#### nc_deck_delete_board

Delete a board and all its contents.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /apps/deck/api/v1.0/boards/{board_id}`. Requires board owner permissions. This is a soft delete -- the board moves to Deck's trash and stays recoverable. Permanent removal is not exposed via the API; use the Deck web UI or wait for the retention job.

### Stacks

#### nc_deck_list_stacks

List all stacks (columns) in a board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards/{board_id}/stacks`. Returns stacks with their cards included. Card descriptions longer than 500 characters are truncated with a note -- use `nc_deck_get_card` for the full text.

#### nc_deck_get_stack

Get details of a specific stack.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}`.

#### nc_deck_create_stack

Create a new stack in a board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `title` | string | Yes | Stack title |
| `order` | string | No | Sort order (number) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /apps/deck/api/v1.0/boards/{board_id}/stacks`.

#### nc_deck_update_stack

Update a stack's title or order.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `title` | string | No | New title |
| `order` | string | No | New sort order |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}`.

#### nc_deck_delete_stack

Delete a stack and all its cards.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}`.

### Cards

#### nc_deck_list_cards

List all cards in a stack.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}`. Extracts the `cards` array from the stack response. Card descriptions longer than 500 characters are truncated with a note -- use `nc_deck_get_card` for the full text.

#### nc_deck_get_card

Get full details of a specific card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}/cards/{card_id}`.

#### nc_deck_create_card

Create a new card in a stack.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `title` | string | Yes | Card title |
| `description` | string | No | Card description (Markdown) |
| `duedate` | string | No | Due date (ISO-8601) |
| `startdate` | string | No | Start date (ISO-8601) |
| `color` | string | No | Hex color without `#` (e.g. `31CC7C`) |
| `labels` | string | No | Comma-separated label IDs to attach right away |
| `users` | string | No | Comma-separated user IDs to assign right away |
| `order` | string | No | Sort order |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}/cards`. Sets `type: "plain"` and `order: 999` as defaults. `labels` are sent as JSON numbers -- Deck ignores IDs that arrive as strings.

#### nc_deck_update_card

Update a card's properties.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `title` | string | No | New title |
| `description` | string | No | New description |
| `duedate` | string | No | New due date (ISO-8601) |
| `startdate` | string | No | New start date (ISO-8601) |
| `order` | string | No | New sort order |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}/cards/{card_id}`. The done flag is **not** part of this API -- `CardApiController::update()` has no `done` parameter. Use `nc_deck_set_card_done`.

#### nc_deck_set_card_done

Mark a card as done or clear the flag.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `card_id` | string | Yes | Card ID |
| `done` | boolean | Yes | `true` marks the card done, `false` clears it |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /index.php/apps/deck/cards/{card_id}/done` or `/undone` -- Deck's *internal* routes, which take the card ID alone with no board or stack. These routes are not CSRF-exempt; the request passes because Nextcloud's `Request::passesCSRFCheck()` returns true as soon as the `OCS-APIRequest` header is present. Returns the updated card, whose `done` field carries the completion timestamp.

#### nc_deck_delete_card

Delete a card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}/cards/{card_id}`.

#### nc_deck_archive_card

Archive a card (hides it from the board view without deleting).

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}/cards/{card_id}/archive`.

#### nc_deck_unarchive_card

Restore an archived card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/deck/api/v1.0/boards/{board_id}/stacks/{stack_id}/cards/{card_id}/unarchive`.

#### nc_deck_reorder_card

Move a card to a different stack or position.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Current stack ID |
| `card_id` | string | Yes | Card ID |
| `target_stack_id` | string | Yes | Target stack ID |
| `order` | string | Yes | New position order |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/deck/api/v1.0/boards/{board_id}/stacks/{target_stack_id}/cards/{card_id}/reorder` with `stackId` and `order` body. The **target** stack goes into the path: the handler binds `$stackId` from the route and Nextcloud lets the URL segment win over the body, so passing the source stack answers HTTP 200 while the card never moves. Returns the cards whose order changed.

### Comments and Attachments

#### nc_deck_card_comments

Read or manage the comments of a card. One tool, four actions.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `list`, `create`, `update`, or `delete` |
| `card_id` | string | Yes | Card ID |
| `message` | string | For create/update | Comment text |
| `comment_id` | string | For update/delete | Comment ID |
| `parent_id` | string | No | Comment ID to reply to (create) |
| `limit` | string | No | Max comments to return (list, default 20) |
| `offset` | string | No | Offset into the comment list (list) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `/ocs/v2.php/apps/deck/api/v1.0/cards/{card_id}/comments[/{comment_id}]`. Comments are the one part of Deck that lives on OCS routes rather than the `/api/v1.0` REST tree, so responses arrive inside the OCS envelope.

#### nc_deck_card_attachments

Read or manage the attachments of a card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `list`, `upload`, `download`, or `delete` |
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `filename` | string | For upload | File name |
| `content` | string | For upload | File content (text, or base64 with `content_type` ending in `;base64`) |
| `content_type` | string | No | MIME type; add `;base64` for binary content |
| `attachment_id` | string | For download/delete | Attachment ID from `list` |
| `attachment_type` | string | No | `deck_file` (default) or `file` for attachments stored in the Files app |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `/apps/deck/api/v1.1/boards/{board_id}/stacks/{stack_id}/cards/{card_id}/attachments[/{type}/{attachment_id}]`. API **v1.1**, not v1.0: v1.0 filters `type=file` out of the listing and its routes carry no type segment. Uploads go as `multipart/form-data` with the fields `type` and `data` plus the file under `file` -- `data` looks redundant next to the upload but is a required parameter, and omitting it answers an empty HTTP 400. Uploading a name that already exists answers HTTP 409 with the existing attachment.

### Labels

#### nc_deck_list_labels

List all labels in a board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /apps/deck/api/v1.0/boards/{board_id}`. Extracts the `labels` array from the board response.

#### nc_deck_create_label

Create a new label in a board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `title` | string | Yes | Label title |
| `color` | string | Yes | Hex color without `#` (e.g., `31CC7C`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /apps/deck/api/v1.0/boards/{board_id}/labels`.

#### nc_deck_update_label

Update a label's title or color.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `label_id` | string | Yes | Label ID |
| `title` | string | No | New title |
| `color` | string | No | New hex color without `#` |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /apps/deck/api/v1.0/boards/{board_id}/labels/{label_id}`.

#### nc_deck_delete_label

Delete a label from a board.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `label_id` | string | Yes | Label ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /apps/deck/api/v1.0/boards/{board_id}/labels/{label_id}`.

### Label and User Assignments

#### nc_deck_assign_label

Assign a label to a card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `label_id` | string | Yes | Label ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT .../cards/{card_id}/assignLabel` with `labelId` body.

#### nc_deck_remove_label

Remove a label from a card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `label_id` | string | Yes | Label ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT .../cards/{card_id}/removeLabel` with `labelId` body.

#### nc_deck_assign_user

Assign a user to a card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `user_id` | string | Yes | User ID to assign |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT .../cards/{card_id}/assignUser` with `userId` body.

#### nc_deck_unassign_user

Remove a user assignment from a card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `board_id` | string | Yes | Board ID |
| `stack_id` | string | Yes | Stack ID |
| `card_id` | string | Yes | Card ID |
| `user_id` | string | Yes | User ID to unassign |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT .../cards/{card_id}/unassignUser` with `userId` body.

### Bulk

#### nc_deck_bulk_cards

Run one action over many cards in a single call — the server loops over the IDs instead of the client sending one request per card.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `done`, `undone`, `archive`, `unarchive`, `delete`, `move`, `update`, `assign_label`, `remove_label`, `assign_user`, `unassign_user` |
| `card_ids` | array\|string | Yes | Card IDs; an array or a comma-separated string. At most 100 per call |
| `board_id` | string | Except done/undone | Board ID |
| `stack_id` | string | Except done/undone | Stack the cards currently live in |
| `target_stack_id` | string | For move | Target stack |
| `order` | string | No | Position of the first card in the target stack (move, default 0); the others follow it |
| `description` | string | For update | New description |
| `duedate` | string | For update | New due date (ISO-8601) |
| `startdate` | string | For update | New start date (ISO-8601) |
| `label_id` | string | For assign_label/remove_label | Label ID |
| `user_id` | string | For assign_user/unassign_user | User ID |
| `instance` | string | No | Nextcloud instance name |

`title` is not offered for `update`: giving every card the same title is not a bulk edit.

**Under the hood:** Everything the action needs beyond the card ID is validated before the first request, so a missing `board_id` fails the call once instead of once per card. `done`/`undone` go through Deck's internal routes (`PUT /index.php/apps/deck/cards/{id}/done|undone`), which take the card ID alone — the other actions use the REST routes, which carry board and stack in the path, and `update` runs the same fetch-merge-put as `nc_deck_update_card`. Best effort: a card that fails does not stop the rest. Returns `done: 18 of 20 cards` plus one line per failure.

---

## Talk

**Required app:** [Talk (Spreed)](https://apps.nextcloud.com/apps/spreed)
**Required permissions:** User must have Talk enabled. Conversation-level permissions apply per room.
**API used:** OCS `/ocs/v2.php/apps/spreed/api/v4` for conversations, `/ocs/v2.php/apps/spreed/api/v1` for chat.
Talk versions its endpoints per resource -- calling `/chat` on v4 answers OCS 998 ("Invalid query"), which reads like a syntax error rather than a version mismatch.

### nc_talk_list_conversations

List all conversations the user is part of.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /ocs/v2.php/apps/spreed/api/v4/room` with OCS envelope unwrapping. Returns compact list with `token`, `name`, `displayName`, `type`, `participantType`, and `unreadMessages`.

Room types: `1` = one-to-one, `2` = group, `3` = public.

### nc_talk_get_conversation

Get details of a specific conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | Conversation token |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /ocs/v2.php/apps/spreed/api/v4/room/{token}`.

### nc_talk_create_conversation

Create a new conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `room_type` | string | Yes | Room type: `1` = one-to-one, `2` = group, `3` = public |
| `room_name` | string | Yes | Room name (required for group/public) |
| `invite` | string | No | User ID to invite (for one-to-one) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /ocs/v2.php/apps/spreed/api/v4/room` with `roomType`, `roomName`, and optional `invite`.

### nc_talk_leave_conversation

Leave a conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | Conversation token |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /ocs/v2.php/apps/spreed/api/v4/room/{token}/participants/self`.

### nc_talk_send_message

Send a message to a conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | Conversation token |
| `message` | string | Yes | Message text |
| `reply_to` | string | No | Message ID to reply to |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /ocs/v2.php/apps/spreed/api/v1/chat/{token}` with `message` and optional `replyTo`.

### nc_talk_read_messages

Read messages from a conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | Conversation token |
| `limit` | string | No | Max messages to return (default `50`) |
| `look_into_future` | string | No | `0` for history (default), `1` for new messages |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /ocs/v2.php/apps/spreed/api/v1/chat/{token}?limit=...&lookIntoFuture=...`. Returns compact list with `id`, `actorDisplayName`, `message`, `timestamp`, and `messageType`.

### nc_talk_delete_message

Delete a message from a conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | Conversation token |
| `message_id` | string | Yes | Message ID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /ocs/v2.php/apps/spreed/api/v1/chat/{token}/{message_id}`.

### nc_talk_add_participant

Add a participant to a conversation.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `token` | string | Yes | Conversation token |
| `new_participant` | string | Yes | User ID to add |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `POST /ocs/v2.php/apps/spreed/api/v4/room/{token}/participants` with `newParticipant`.

---

## Search

**Required app:** None (Unified Search is a Nextcloud core feature).
**Required permissions:** Search results are filtered by the user's permissions -- only content accessible to the user appears.
**API used:** OCS `/ocs/v2.php/search/providers`
**Recommended app:** [Full text search](https://apps.nextcloud.com/apps/fulltextsearch) with [Full text search - Files](https://apps.nextcloud.com/apps/files_fulltextsearch) and an Elasticsearch/OpenSearch backend. This enables the `fulltextsearch` provider, which searches file **content** rather than just filenames.

### nc_search_providers

List available search providers on the Nextcloud instance.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /ocs/v2.php/search/providers`. Returns `id` and `name` for each provider. Common providers: `files`, `fulltextsearch`, `notes`, `deck`, `calendar_event`, `contacts`.

### nc_search_query

Search a specific provider.

> The tool is named `nc_search_query`, not `nc_search` -- the shorter name was historically taken by a loader stub and is kept for client compatibility.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `provider` | string | Yes | Provider ID (use `nc_search_providers` to discover available ones) |
| `query` | string | Yes | Search query |
| `cursor` | string | No | Pagination cursor from previous results |
| `limit` | string | No | Max results (default `20`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /ocs/v2.php/search/providers/{provider}/search?term={query}&limit={limit}`. Search runs entirely server-side -- no documents are downloaded to the MCP server.

### nc_search_all

Search across all available providers at once.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `query` | string | Yes | Search query |
| `limit` | string | No | Max results per provider (default `5`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** First fetches the list of providers, then queries each one sequentially. Results are grouped by provider ID. Errors from individual providers are included in the result rather than failing the entire operation.

---

## Calendar (10 tools)

**Required app:** None (CalDAV is a Nextcloud core feature).
**Required permissions:** Calendar read/write permissions for the configured user.
**API used:** CalDAV at `/remote.php/dav/calendars/{username}/`

Calendar tools use the CalDAV protocol with iCalendar (RFC 5545) format for event data.

**Timezones:** datetimes are given without a zone designator (`2026-08-15T10:00:00`) and are
interpreted in the instance's configured timezone (see [Quick Start](quick-start.md#timezone)).
With a timezone configured, events are written as `DTSTART;TZID=<zone>` plus a generated
`VTIMEZONE` block, so an event requested for 10:00 shows up at 10:00 and recurring series keep
their local time across daylight saving changes. Without one the values are written as UTC.
Date-only values stay `VALUE=DATE` and carry no zone.

### nc_calendar_list

List all calendars.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PROPFIND /remote.php/dav/calendars/{username}/` with `Depth: 1`. Requests `displayname`, `resourcetype`, `getctag`, and `calendar-color`. Filters to only return resources with the `calendar` resourcetype.

### nc_calendar_manage

Create or delete a calendar.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `create` or `delete` |
| `calendar_name` | string | Yes | Calendar name (URL slug) |
| `display_name` | string | No | Display name (for create, defaults to `calendar_name`) |
| `description` | string | No | Calendar description (for create) |
| `color` | string | No | Hex color (for create, e.g., `#1976D2`, default `#1976D2`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Create uses `MKCALENDAR` with an XML body setting the display name, description, and color. Delete uses `DELETE`.

### nc_calendar_create_event

Create a calendar event.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar name |
| `title` | string | Yes | Event title |
| `start_datetime` | string | Yes | Start: ISO format `2025-01-15T14:00:00` or date-only `2025-01-15` |
| `end_datetime` | string | No | End datetime (defaults to 1 hour after start) |
| `all_day` | boolean | No | All-day event (a time given in `start_datetime` is dropped) |
| `description` | string | No | Event description |
| `location` | string | No | Event location |
| `categories` | string | No | Comma-separated categories |
| `status` | string | No | `CONFIRMED`, `TENTATIVE`, or `CANCELLED` (default `CONFIRMED`) |
| `attendees` | string | No | Comma-separated email addresses |
| `recurrence_rule` | string | No | RFC 5545 RRULE (e.g., `FREQ=WEEKLY;COUNT=10`) |
| `reminder_minutes` | string | No | Minutes before event for reminder (default `15`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Builds a VCALENDAR with a VEVENT component, generates a unique UID, and PUTs it as `text/calendar` to the CalDAV path. Date-only values use `DTSTART;VALUE=DATE`, datetime values use standard `DTSTART`. Attendees are added as `ATTENDEE;CN=...;RSVP=TRUE:mailto:...` properties. When `reminder_minutes` is greater than 0, a VALARM component with `ACTION:DISPLAY` is appended inside the VEVENT.

### nc_calendar_list_events

List events in a calendar within a date range.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar name |
| `start_date` | string | No | Start date (YYYY-MM-DD) |
| `end_date` | string | No | End date (YYYY-MM-DD) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `REPORT` with a `calendar-query` body filtering for `VEVENT` components. If both dates are provided, adds a `time-range` filter together with `cal:expand`, so the server returns one component per occurrence instead of the master component of a recurring series. Parses the iCalendar data from each response and returns event properties as JSON; a `TZID` parameter is preserved alongside its property as `<PROPERTY>_TZID`, and properties that legitimately repeat (`ATTENDEE`, `EXDATE`, ...) are returned newline-separated.

### nc_calendar_get_event

Get a specific event by UID.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar name |
| `event_uid` | string | Yes | Event UID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /remote.php/dav/calendars/{username}/{calendar}/{uid}.ics`. Parses the iCalendar response and returns the VEVENT properties as JSON.

### nc_calendar_update_event

Update an existing event (fetch-modify-put).

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar name |
| `event_uid` | string | Yes | Event UID |
| `title` | string | No | New title |
| `start_datetime` | string | No | New start datetime |
| `end_datetime` | string | No | New end datetime |
| `description` | string | No | New description |
| `location` | string | No | New location |
| `status` | string | No | New status |
| `categories` | string | No | New categories |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches the current `.ics` file via `GET`, patches the specified iCalendar properties in the raw text (preserving all unmodified properties), and PUTs the modified content back. Only provided fields are changed.

### nc_calendar_delete_event

Delete a calendar event.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar name |
| `event_uid` | string | Yes | Event UID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /remote.php/dav/calendars/{username}/{calendar}/{uid}.ics`.

### nc_calendar_upcoming

Get upcoming events in the next N days.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `days_ahead` | string | No | Number of days to look ahead (default `7`) |
| `calendar_name` | string | No | Specific calendar (empty = all calendars) |
| `limit` | string | No | Max events to return (default `20`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** If no calendar is specified, first lists all calendars via `PROPFIND`, then queries each with a `REPORT` using a time-range filter from now to N days ahead. Aggregates and limits results across all calendars.

### nc_calendar_find_availability

Find available time slots for scheduling meetings.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `duration_minutes` | string | Yes | Required meeting duration in minutes |
| `date_range_start` | string | No | Start date (YYYY-MM-DD, default today) |
| `date_range_end` | string | No | End date (YYYY-MM-DD, default +7 days) |
| `business_hours_start` | string | No | Business hours start (HH:MM, default `09:00`) |
| `business_hours_end` | string | No | Business hours end (HH:MM, default `17:00`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches all events across all calendars in the date range, builds a list of busy slots, then scans business hours (weekdays only) to find contiguous free slots of the requested duration. Returns up to 20 available slots.

### nc_calendar_bulk_operations

Bulk update or delete events matching filter criteria.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `operation` | string | Yes | `delete` or `update` |
| `calendar_name` | string | Yes | Calendar to operate on |
| `title_contains` | string | No | Filter: title must contain this text (case-insensitive) |
| `categories` | string | No | Filter: comma-separated categories |
| `start_date` | string | No | Filter: events after this date (YYYY-MM-DD) |
| `end_date` | string | No | Filter: events before this date (YYYY-MM-DD) |
| `new_title` | string | No | For update: new title |
| `new_description` | string | No | For update: new description |
| `new_location` | string | No | For update: new location |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches events matching the date range filter via `REPORT`, applies the title filter client-side, then iterates: `DELETE` for each matching event (delete operation) or fetch-modify-put for each (update operation). Returns the count of affected events.

---

## Tasks

**Required app:** None (tasks are standard CalDAV VTODOs). The [Tasks](https://apps.nextcloud.com/apps/tasks) app provides a UI but is not required for API access.
**Required permissions:** Calendar read/write permissions (tasks live in calendars).
**API used:** CalDAV at `/remote.php/dav/calendars/{username}/`

Tasks are VTODO components stored in CalDAV calendars alongside VEVENT components.

### nc_tasks_list

List tasks from a calendar/task list.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar/task list name |
| `status_filter` | string | No | Filter: `NEEDS-ACTION`, `IN-PROCESS`, `COMPLETED`, `CANCELLED` |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `REPORT` with `calendar-query` filtering for `VTODO` components. Parses iCalendar data and optionally filters by status client-side. Returns task properties including `href` and `etag`.

### nc_tasks_create

Create a new task.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar/task list name |
| `summary` | string | Yes | Task summary/title |
| `description` | string | No | Task description |
| `due` | string | No | Due date (YYYY-MM-DD or ISO datetime) |
| `priority` | string | No | Priority 1-9 (1 = highest, 9 = lowest) |
| `categories` | string | No | Comma-separated categories |
| `status` | string | No | `NEEDS-ACTION` (default), `IN-PROCESS`, `COMPLETED`, `CANCELLED` |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Builds a VCALENDAR with a VTODO component. Date-only due dates use `DUE;VALUE=DATE`, datetimes use standard `DUE`. Generates a unique UID and PUTs as `text/calendar`.

### nc_tasks_update

Update an existing task (fetch-modify-put).

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar/task list name |
| `task_uid` | string | Yes | Task UID |
| `summary` | string | No | New summary |
| `description` | string | No | New description |
| `due` | string | No | New due date |
| `priority` | string | No | New priority |
| `status` | string | No | New status |
| `percent_complete` | string | No | Percent complete (0-100) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches the current `.ics` file, patches VTODO properties, PUTs back. When status is set to `COMPLETED`, automatically sets `COMPLETED` timestamp and `PERCENT-COMPLETE: 100`.

### nc_tasks_delete

Delete a task.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `calendar_name` | string | Yes | Calendar/task list name |
| `task_uid` | string | Yes | Task UID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /remote.php/dav/calendars/{username}/{calendar}/{uid}.ics`.

### nc_tasks_bulk

Update or delete many tasks in a single call.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `update` or `delete` |
| `calendar_name` | string | Yes | Calendar/task list name |
| `task_uids` | array\|string | Yes | Task UIDs; an array or a comma-separated string. At most 100 per call |
| `status` | string | For update | `NEEDS-ACTION`, `IN-PROCESS`, `COMPLETED`, `CANCELLED` |
| `percent_complete` | string | For update | Percent complete (0-100) |
| `due` | string | For update | New due date (`YYYY-MM-DD` or ISO datetime) |
| `priority` | string | For update | New priority (1-9) |
| `description` | string | For update | New description |
| `instance` | string | No | Nextcloud instance name |

`summary` is not offered: giving every task the same title is not a bulk edit.

**Under the hood:** Loops over the UIDs. CalDAV has no partial update, so `update` fetches each object, replaces the properties and writes the whole thing back — `status: COMPLETED` also sets `COMPLETED` and `PERCENT-COMPLETE: 100`, exactly like `nc_tasks_update`. The calendar name and every UID are checked for path separators first: both land in the path of an authenticated request. Best effort: a task that fails does not stop the rest. Returns `update: 18 of 20 tasks` plus one line per failure.

---

## Files (10 tools)

**Required app:** None (WebDAV is a Nextcloud core feature).
**Required permissions:** File read/write permissions for the configured user. Individual file/folder permissions (shares, group folders) are enforced by Nextcloud.
**API used:** WebDAV at `/remote.php/webdav/`
**Recommended app:** [Full text search - Files](https://apps.nextcloud.com/apps/files_fulltextsearch) -- enables content search (not just filename) via the `nc_search_query` tool.

### nc_files_list

List files and directories in a path.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `path` | string | No | Directory path (empty for root) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PROPFIND /remote.php/webdav/{path}` with `Depth: 1`. Requests `displayname`, `getcontenttype`, `getcontentlength`, `getlastmodified`, `resourcetype`, `fileid`, and `favorite`. Skips the first response (the directory itself). Returns `name`, `href`, `type` (file/directory), `content_type`, `size`, `last_modified`, and `favorite` status.

### nc_files_read

Read file content.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `path` | string | Yes | File path |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `GET /remote.php/webdav/{path}`. If the content is valid UTF-8, returns it as text. Otherwise, returns base64-encoded content with a `[binary, N bytes, base64]` prefix.

### nc_files_write

Write content to a file (creates or overwrites).

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `path` | string | Yes | File path |
| `content` | string | Yes | File content (text, or base64 with content_type ending in `;base64`) |
| `content_type` | string | No | MIME type (default `text/plain`). Add `;base64` suffix for binary data |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PUT /remote.php/webdav/{path}`. If `content_type` ends with `;base64`, the content is base64-decoded before upload.

### nc_files_mkdir

Create a directory.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `path` | string | Yes | Directory path |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `MKCOL /remote.php/webdav/{path}`.

### nc_files_delete

Delete a file or directory.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `path` | string | Yes | Path to delete |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /remote.php/webdav/{path}`. Deletes directories recursively.

### nc_files_move

Move or rename a file/directory.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `source_path` | string | Yes | Source path |
| `destination_path` | string | Yes | Destination path |
| `overwrite` | boolean | No | Overwrite if destination exists (default `false`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `MOVE /remote.php/webdav/{source}` with `Destination` header set to the full URL of the target path and `Overwrite: T/F` header.

### nc_files_copy

Copy a file/directory.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `source_path` | string | Yes | Source path |
| `destination_path` | string | Yes | Destination path |
| `overwrite` | boolean | No | Overwrite if destination exists (default `false`) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `COPY /remote.php/webdav/{source}` with `Destination` header set to the full URL of the target path.

### nc_files_search

Search for files by name pattern, MIME type, or favorites.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `name_pattern` | string | No | File name pattern with `%` wildcard (e.g., `%report%`) |
| `mime_type` | string | No | MIME type with `%` wildcard (e.g., `image/%`) |
| `only_favorites` | boolean | No | Only return favorited files |
| `scope` | string | No | Directory to search in (empty for all files) |
| `limit` | string | No | Max results |
| `instance` | string | No | Nextcloud instance name |

At least one search condition is required.

**Under the hood:** `SEARCH /remote.php/dav/` with a WebDAV SEARCH XML body, scoped to `/files/{username}/{scope}`. Nextcloud registers the SEARCH plugin on the dav endpoint only; against `/remote.php/webdav` it answers HTTP 501. Conditions are combined with `<d:and>` when multiple are specified. Search runs server-side.

### nc_files_shares

List or manage file shares -- internal shares as well as public links.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `list`, `create`, `update`, or `delete` |
| `path` | string | For create | File or folder path; filters the listing |
| `share_type` | string | For create | `0`=user, `1`=group, `3`=public link, `4`=email, `7`=circle, `10`=Talk conversation |
| `share_with` | string | For create | User ID, group ID or email; omit for a public link |
| `permissions` | string | No | Bits: `1`=read, `2`=update, `4`=create, `8`=delete, `16`=share, `31`=all |
| `password` | string | No | Password protection for a public link |
| `expire_date` | string | No | Expiry date (`YYYY-MM-DD`) |
| `note` | string | No | Note shown to the recipient |
| `share_id` | string | For update/delete | Share ID; with `list` it reads a single share |
| `reshares` | boolean | No | List: include shares created by other users |
| `subfiles` | boolean | No | List: include shares inside the given folder |
| `public_upload` | boolean | No | Allow uploads into a public link share of a folder |
| `instance` | string | No | Nextcloud instance name |

On `update`, passing `password`, `expire_date` or `note` as an empty string removes that setting; omitting the argument leaves it unchanged.

**Under the hood:** `/ocs/v2.php/apps/files_sharing/api/v1/shares[/{share_id}]` via the OCS envelope. Responses are reduced to the fields worth reading (`id`, `share_type`, `share_with`, `path`, `permissions`, `url`, `token`, `expiration`, `note`) -- a share object carries around thirty, most of them internal bookkeeping.

### nc_files_bulk

Delete, move or copy many files in a single call.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `action` | string | Yes | `delete`, `move`, or `copy` |
| `paths` | array\|string | Yes | Paths relative to the files root. At most 100 per call. Prefer the array form -- file names may contain commas |
| `destination_dir` | string | For move/copy | Target directory; it has to exist already |
| `overwrite` | boolean | No | Overwrite existing files at the destination (default false) |
| `instance` | string | No | Nextcloud instance name |

`move` and `copy` keep each file's name and only change its directory: a bulk call cannot give twenty files one target name.

**Under the hood:** Loops over the paths with `DELETE`, `MOVE` or `COPY` on `/remote.php/webdav/`, the destination being `destination_dir` plus the source's base name. Every path is checked for `..` segments first, so a bulk call cannot climb out of the files root. Best effort: a file that fails does not stop the rest. Returns `move: 18 of 20 files` plus one line per failure.

---

## Contacts

**Required app:** [Contacts](https://apps.nextcloud.com/apps/contacts) (provides the UI, but CardDAV works without it). CardDAV is a Nextcloud core feature.
**Required permissions:** Address book read/write permissions for the configured user.
**API used:** CardDAV at `/remote.php/dav/addressbooks/users/{username}/`

Contacts are stored as vCard 4.0 files in CardDAV address books.

### nc_contacts_list_addressbooks

List all address books.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PROPFIND /remote.php/dav/addressbooks/users/{username}/` with `Depth: 1`. Filters to resources with the `addressbook` resourcetype. Returns `name` (URL slug) and `display_name`.

### nc_contacts_list

List contacts in an address book.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `addressbook` | string | Yes | Address book name (URL slug, e.g., `contacts`) |
| `limit` | string | No | Max contacts to return (default `100`, `0` = no limit) |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `PROPFIND /{addressbook}/` with `Depth: 1`, requesting `getetag` and `card:address-data`. Parses each vCard and returns structured contact data with `href` and `etag`.

Embedded binary properties (`PHOTO`, `LOGO`, `SOUND`, `KEY`) are replaced by a `<binary, N bytes>` marker; the same properties given as a URI are kept as-is. Without this the system address book (`z-server-generated--system`) returns several megabytes of base64 avatars in one response. When the limit truncates the result, the response says how many contacts exist.

### nc_contacts_create

Create a new contact.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `addressbook` | string | Yes | Address book name |
| `uid` | string | Yes | Unique ID for the contact |
| `full_name` | string | Yes | Full name (FN field) |
| `email` | string | No | Email address |
| `phone` | string | No | Phone number |
| `organization` | string | No | Organization |
| `title` | string | No | Job title |
| `note` | string | No | Note |
| `address` | string | No | Postal address (see note below) |
| `birthday` | string | No | Birthday (`YYYY-MM-DD`) |
| `url` | string | No | Website URL |
| `nickname` | string | No | Nickname |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Builds a vCard 4.0 with the provided fields and PUTs it as `text/vcard` to `/{addressbook}/{uid}.vcf`.

`address` maps to vCard's seven-part `ADR` value. Plain text is placed in the street component (`;;<value>;;;;`), because written as-is it would land in the post office box field and render as a stray line above the address. Pass the full form for control over every component: `pobox;extended;street;city;region;postcode;country`.

### nc_contacts_update

Update an existing contact (fetch-modify-put).

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `addressbook` | string | Yes | Address book name |
| `uid` | string | Yes | Contact UID |
| `full_name` | string | No | New full name |
| `email` | string | No | New email |
| `phone` | string | No | New phone |
| `organization` | string | No | New organization |
| `title` | string | No | New job title |
| `note` | string | No | New note |
| `address` | string | No | New postal address (same format as in `nc_contacts_create`) |
| `birthday` | string | No | New birthday (`YYYY-MM-DD`) |
| `url` | string | No | New website URL |
| `nickname` | string | No | New nickname |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** Fetches the current `.vcf` file via `GET`, patches the specified vCard properties in the raw text (preserving all unmodified properties), and PUTs the modified content back.

Passing a field as an empty string removes that property; omitting it leaves the property untouched. `full_name` is exempt -- a vCard must carry `FN`. Values are escaped per RFC 6350, so text containing newlines or semicolons cannot inject further properties.

### nc_contacts_delete

Delete a contact.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `addressbook` | string | Yes | Address book name |
| `uid` | string | Yes | Contact UID |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `DELETE /{addressbook}/{uid}.vcf`.

### nc_contacts_create_addressbook

Create a new address book.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `name` | string | Yes | Address book URL name (slug) |
| `display_name` | string | Yes | Display name |
| `instance` | string | No | Nextcloud instance name |

**Under the hood:** `MKCOL /{name}/` with a CardDAV-specific XML body that sets the `resourcetype` to `collection` + `addressbook` and the `displayname`.
