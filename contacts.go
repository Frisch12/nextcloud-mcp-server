package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func contactsBasePath(nc *NextcloudClient) string {
	return fmt.Sprintf("/remote.php/dav/addressbooks/users/%s", nc.username)
}

func registerContactsTools(srv *server.MCPServer, reg *Registry) {
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, uses default if omitted)"))

	// ── nc_contacts_list_addressbooks ──
	srv.AddTool(
		mcp.NewTool("nc_contacts_list_addressbooks",
			mcp.WithDescription("List all address books"),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			body := buildPropfindBody("d:displayname", "d:resourcetype")
			data, status, err := nc.doXML("PROPFIND", contactsBasePath(nc)+"/", body, map[string]string{"Depth": "1"})
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}
			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var books []map[string]string
			basePath := contactsBasePath(nc) + "/"
			for _, r := range ms.Responses {
				if r.Href == basePath {
					continue
				}
				prop := extractPropOK(r)
				if prop == nil || prop.ResourceType.Addressbook == nil {
					continue
				}
				name := strings.TrimSuffix(strings.TrimPrefix(r.Href, basePath), "/")
				books = append(books, map[string]string{
					"name":         name,
					"display_name": prop.DisplayName,
				})
			}
			out, _ := json.MarshalIndent(books, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_contacts_list ──
	srv.AddTool(
		mcp.NewTool("nc_contacts_list",
			mcp.WithDescription("List all contacts in an address book"),
			mcp.WithString("addressbook", mcp.Description("Address book name (URI slug, e.g., 'contacts')"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			abPath := fmt.Sprintf("%s/%s/", contactsBasePath(nc), req.GetString("addressbook", ""))
			body := buildPropfindBody("d:getetag", "card:address-data")
			data, status, err := nc.doXML("PROPFIND", abPath, body, map[string]string{"Depth": "1"})
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusMultiStatus && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
			}
			ms, err := parseMultistatus(data)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			var contacts []map[string]any
			for _, r := range ms.Responses {
				prop := extractPropOK(r)
				if prop == nil || prop.AddressData == "" {
					continue
				}
				card := parseVCard(prop.AddressData)
				if card != nil {
					card["href"] = r.Href
					card["etag"] = prop.Etag
					contacts = append(contacts, card)
				}
			}
			out, _ := json.MarshalIndent(contacts, "", "  ")
			return mcp.NewToolResultText(string(out)), nil
		},
	)

	// ── nc_contacts_create ──
	srv.AddTool(
		mcp.NewTool("nc_contacts_create",
			mcp.WithDescription("Create a new contact"),
			mcp.WithString("addressbook", mcp.Description("Address book name"), mcp.Required()),
			mcp.WithString("uid", mcp.Description("Unique ID for the contact"), mcp.Required()),
			mcp.WithString("full_name", mcp.Description("Full name (FN)"), mcp.Required()),
			mcp.WithString("email", mcp.Description("Email address")),
			mcp.WithString("phone", mcp.Description("Phone number")),
			mcp.WithString("organization", mcp.Description("Organization")),
			mcp.WithString("title", mcp.Description("Job title")),
			mcp.WithString("note", mcp.Description("Note")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			uid := req.GetString("uid", "")
			fields := map[string]any{
				"fn": req.GetString("full_name", ""),
			}
			if v := req.GetString("email", ""); v != "" {
				fields["email"] = v
			}
			if v := req.GetString("phone", ""); v != "" {
				fields["tel"] = v
			}
			if v := req.GetString("organization", ""); v != "" {
				fields["org"] = v
			}
			if v := req.GetString("title", ""); v != "" {
				fields["title"] = v
			}
			if v := req.GetString("note", ""); v != "" {
				fields["note"] = v
			}

			vcard := buildVCard(uid, fields)
			path := fmt.Sprintf("%s/%s/%s.vcf", contactsBasePath(nc), req.GetString("addressbook", ""), uid)
			headers := map[string]string{"Content-Type": "text/vcard; charset=utf-8"}
			_, status, err := nc.doRaw("PUT", path, []byte(vcard), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating contact", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Contact created: %s (UID: %s)", req.GetString("full_name", ""), uid)), nil
		},
	)

	// ── nc_contacts_update ──
	srv.AddTool(
		mcp.NewTool("nc_contacts_update",
			mcp.WithDescription("Update an existing contact. Fetches current vCard, applies changes, and saves"),
			mcp.WithString("addressbook", mcp.Description("Address book name"), mcp.Required()),
			mcp.WithString("uid", mcp.Description("Contact UID"), mcp.Required()),
			mcp.WithString("full_name", mcp.Description("New full name")),
			mcp.WithString("email", mcp.Description("New email")),
			mcp.WithString("phone", mcp.Description("New phone")),
			mcp.WithString("organization", mcp.Description("New organization")),
			mcp.WithString("title", mcp.Description("New job title")),
			mcp.WithString("note", mcp.Description("New note")),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}

			uid := req.GetString("uid", "")
			path := fmt.Sprintf("%s/%s/%s.vcf", contactsBasePath(nc), req.GetString("addressbook", ""), uid)

			// Fetch current
			data, status, err := nc.doRaw("GET", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching contact", status)), nil
			}

			updates := map[string]any{}
			if v := req.GetString("full_name", ""); v != "" {
				updates["fn"] = v
			}
			if v := req.GetString("email", ""); v != "" {
				updates["email"] = v
			}
			if v := req.GetString("phone", ""); v != "" {
				updates["tel"] = v
			}
			if v := req.GetString("organization", ""); v != "" {
				updates["org"] = v
			}
			if v := req.GetString("title", ""); v != "" {
				updates["title"] = v
			}
			if v := req.GetString("note", ""); v != "" {
				updates["note"] = v
			}

			updated := updateVCard(string(data), updates)
			headers := map[string]string{"Content-Type": "text/vcard; charset=utf-8"}
			_, status, err = nc.doRaw("PUT", path, []byte(updated), headers)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d updating contact", status)), nil
			}
			return mcp.NewToolResultText("Contact updated"), nil
		},
	)

	// ── nc_contacts_delete ──
	srv.AddTool(
		mcp.NewTool("nc_contacts_delete",
			mcp.WithDescription("Delete a contact"),
			mcp.WithString("addressbook", mcp.Description("Address book name"), mcp.Required()),
			mcp.WithString("uid", mcp.Description("Contact UID"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			path := fmt.Sprintf("%s/%s/%s.vcf", contactsBasePath(nc), req.GetString("addressbook", ""), req.GetString("uid", ""))
			_, status, err := nc.doRaw("DELETE", path, nil, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusNoContent && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting contact", status)), nil
			}
			return mcp.NewToolResultText("Contact deleted"), nil
		},
	)

	// ── nc_contacts_create_addressbook ──
	srv.AddTool(
		mcp.NewTool("nc_contacts_create_addressbook",
			mcp.WithDescription("Create a new address book"),
			mcp.WithString("name", mcp.Description("Address book URL name"), mcp.Required()),
			mcp.WithString("display_name", mcp.Description("Display name"), mcp.Required()),
			ip,
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			nc, err := reg.GetClient(req.GetString("instance", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			name := req.GetString("name", "")
			displayName := req.GetString("display_name", "")
			path := fmt.Sprintf("%s/%s/", contactsBasePath(nc), name)
			body := buildMkcolAddressbookBody(displayName)
			_, status, err := nc.doXML("MKCOL", path, body, nil)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			if status != http.StatusCreated && status != http.StatusOK {
				return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating addressbook", status)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Address book %q created", displayName)), nil
		},
	)
}
