package contacts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"nextcloud-mcp-go/internal/dav"
	"nextcloud-mcp-go/internal/nextcloud"
)

type service struct {
	reg *nextcloud.Registry
}

func contactsBasePath(nc *nextcloud.Client) string {
	return fmt.Sprintf("/remote.php/dav/addressbooks/users/%s", nc.Username())
}

// pathSegment guards a value that becomes a segment of a DAV path. A slash or
// a control character would move the request to a different collection than the
// caller named, and these requests carry the configured credentials.
func pathSegment(name, v string) error {
	switch {
	case v == "":
		return fmt.Errorf("%s is required", name)
	case strings.ContainsAny(v, `/\`):
		return fmt.Errorf("%s must not contain slashes", name)
	case strings.ContainsAny(v, "\x00\r\n"):
		return fmt.Errorf("%s must not contain control characters", name)
	case v == "." || v == "..":
		return fmt.Errorf("%s is not a valid name", name)
	}
	return nil
}

// contactPaths validates the address book and contact identifiers and returns
// the path of the contact's .vcf file.
func contactPaths(nc *nextcloud.Client, addressbook, uid string) (string, error) {
	if err := pathSegment("addressbook", addressbook); err != nil {
		return "", err
	}
	if err := pathSegment("uid", uid); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/%s/%s.vcf", contactsBasePath(nc), addressbook, uid), nil
}

func (s *service) listAddressbooks(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	body := dav.BuildPropfindBody("d:displayname", "d:resourcetype")
	data, status, err := nc.DoXML("PROPFIND", contactsBasePath(nc)+"/", body, map[string]string{"Depth": "1"})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	books := []map[string]string{}
	basePath := contactsBasePath(nc) + "/"
	for _, r := range ms.Responses {
		if r.Href == basePath {
			continue
		}
		prop := dav.ExtractPropOK(r)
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
}

func (s *service) listContacts(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	addressbook := req.GetString("addressbook", "")
	if err := pathSegment("addressbook", addressbook); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	abPath := fmt.Sprintf("%s/%s/", contactsBasePath(nc), addressbook)
	body := dav.BuildPropfindBody("d:getetag", "card:address-data")
	data, status, err := nc.DoXML("PROPFIND", abPath, body, map[string]string{"Depth": "1"})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusMultiStatus && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d: %s", status, string(data))), nil
	}
	ms, err := dav.ParseMultistatus(data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	limit := 100
	if v := req.GetString("limit", ""); v != "" {
		fmt.Sscanf(v, "%d", &limit)
	}

	contactList := []map[string]any{}
	total := 0
	for _, r := range ms.Responses {
		prop := dav.ExtractPropOK(r)
		if prop == nil || prop.AddressData == "" {
			continue
		}
		card := dav.ParseVCard(prop.AddressData)
		if card == nil {
			continue
		}
		total++
		if limit > 0 && len(contactList) >= limit {
			continue
		}
		card["href"] = r.Href
		card["etag"] = prop.Etag
		contactList = append(contactList, card)
	}
	out, _ := json.MarshalIndent(contactList, "", "  ")
	if total > len(contactList) {
		return mcp.NewToolResultText(fmt.Sprintf("%s\n\n[showing %d of %d contacts — raise 'limit' to see more]",
			string(out), len(contactList), total)), nil
	}
	return mcp.NewToolResultText(string(out)), nil
}

// vcardArgs maps the optional tool arguments onto the vCard property names that
// dav.BuildVCard and dav.UpdateVCard expect.
var vcardArgs = map[string]string{
	"email":        "email",
	"phone":        "tel",
	"organization": "org",
	"title":        "title",
	"note":         "note",
	"birthday":     "bday",
	"url":          "url",
	"nickname":     "nickname",
	"address":      "adr",
}

// vcardFields collects every optional contact field that was passed. An
// argument that is absent stays absent, so an update never blanks a property
// nobody mentioned; an argument passed as an empty string is a deliberate
// "remove this property" and is carried through as such.
func vcardFields(req mcp.CallToolRequest) map[string]any {
	fields := map[string]any{}
	args := req.GetArguments()
	for arg, prop := range vcardArgs {
		raw, present := args[arg]
		if !present {
			continue
		}
		v, ok := raw.(string)
		if !ok {
			continue
		}
		if prop == "adr" && v != "" {
			v = normalizeADR(v)
		}
		fields[prop] = v
	}
	return fields
}

// normalizeADR puts a plain address into the street component of vCard's
// seven-part ADR value. Written as-is it would land in the post office box
// field, where clients render it as a stray line above the actual address.
// A value that already carries semicolons is taken to be structured and passes
// through untouched.
func normalizeADR(v string) string {
	if strings.Contains(v, ";") {
		return v
	}
	return ";;" + v + ";;;;"
}

func (s *service) createContact(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	uid := req.GetString("uid", "")
	fields := vcardFields(req)
	fields["fn"] = req.GetString("full_name", "")

	vcard := dav.BuildVCard(uid, fields)
	path, err := contactPaths(nc, req.GetString("addressbook", ""), uid)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	headers := map[string]string{"Content-Type": "text/vcard; charset=utf-8"}
	_, status, err := nc.DoRaw("PUT", path, []byte(vcard), headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusCreated && status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating contact", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Contact created: %s (UID: %s)", req.GetString("full_name", ""), uid)), nil
}

func (s *service) updateContact(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	uid := req.GetString("uid", "")
	path, err := contactPaths(nc, req.GetString("addressbook", ""), uid)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	data, status, err := nc.DoRaw("GET", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d fetching contact", status)), nil
	}

	updates := vcardFields(req)
	// FN is the one property a vCard must carry, so an empty value is ignored
	// here rather than treated as a removal.
	if v := req.GetString("full_name", ""); v != "" {
		updates["fn"] = v
	}

	updated := dav.UpdateVCard(string(data), updates)
	headers := map[string]string{"Content-Type": "text/vcard; charset=utf-8"}
	_, status, err = nc.DoRaw("PUT", path, []byte(updated), headers)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusNoContent && status != http.StatusOK && status != http.StatusCreated {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d updating contact", status)), nil
	}
	return mcp.NewToolResultText("Contact updated"), nil
}

func (s *service) deleteContact(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path, err := contactPaths(nc, req.GetString("addressbook", ""), req.GetString("uid", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	_, status, err := nc.DoRaw("DELETE", path, nil, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d deleting contact", status)), nil
	}
	return mcp.NewToolResultText("Contact deleted"), nil
}

func (s *service) createAddressbook(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	nc, err := s.reg.GetClient(req.GetString("instance", ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	name := req.GetString("name", "")
	displayName := req.GetString("display_name", "")
	if err := pathSegment("name", name); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path := fmt.Sprintf("%s/%s/", contactsBasePath(nc), name)
	body := dav.BuildMkcolAddressbookBody(displayName)
	_, status, err := nc.DoXML("MKCOL", path, body, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return mcp.NewToolResultError(fmt.Sprintf("HTTP %d creating addressbook", status)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Address book %q created", displayName)), nil
}

// Tools returns all contacts tools.
func Tools(reg *nextcloud.Registry) []server.ServerTool {
	s := &service{reg: reg}
	ip := mcp.WithString("instance", mcp.Description("Nextcloud instance name (optional, defaults to the default instance)"))

	return []server.ServerTool{
		// ── nc_contacts_list_addressbooks ──
		{
			Tool: mcp.NewTool("nc_contacts_list_addressbooks",
				mcp.WithDescription("List all address books"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				ip,
			),
			Handler: s.listAddressbooks,
		},

		// ── nc_contacts_list ──
		{
			Tool: mcp.NewTool("nc_contacts_list",
				mcp.WithDescription("List contacts in an address book. Embedded photos are replaced by a size marker"),
				mcp.WithReadOnlyHintAnnotation(true),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("addressbook", mcp.Description("Address book name (URI slug, e.g., 'contacts')"), mcp.Required()),
				mcp.WithString("limit", mcp.Description("Max contacts to return (default 100, 0 = no limit)")),
				ip,
			),
			Handler: s.listContacts,
		},

		// ── nc_contacts_create ──
		{
			Tool: mcp.NewTool("nc_contacts_create",
				mcp.WithDescription("Create a new contact"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("addressbook", mcp.Description("Address book name (URI slug from nc_contacts_list_addressbooks, e.g. 'contacts')"), mcp.Required()),
				mcp.WithString("uid", mcp.Description("Unique ID for the new contact (any unique string, e.g. a UUID)"), mcp.Required()),
				mcp.WithString("full_name", mcp.Description("Full name (FN)"), mcp.Required()),
				mcp.WithString("email", mcp.Description("Email address")),
				mcp.WithString("phone", mcp.Description("Phone number")),
				mcp.WithString("organization", mcp.Description("Organization")),
				mcp.WithString("title", mcp.Description("Job title")),
				mcp.WithString("note", mcp.Description("Note")),
				mcp.WithString("address", mcp.Description("Postal address. Plain text becomes the street component; pass vCard's 7-part form for full control: 'pobox;extended;street;city;region;postcode;country'")),
				mcp.WithString("birthday", mcp.Description("Birthday (YYYY-MM-DD)")),
				mcp.WithString("url", mcp.Description("Website URL")),
				mcp.WithString("nickname", mcp.Description("Nickname")),
				ip,
			),
			Handler: s.createContact,
		},

		// ── nc_contacts_update ──
		{
			Tool: mcp.NewTool("nc_contacts_update",
				mcp.WithDescription("Update an existing contact. Fetches current vCard, applies changes, and saves"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("addressbook", mcp.Description("Address book name (URI slug from nc_contacts_list_addressbooks, e.g. 'contacts')"), mcp.Required()),
				mcp.WithString("uid", mcp.Description("Contact UID (from nc_contacts_list)"), mcp.Required()),
				mcp.WithString("full_name", mcp.Description("New full name")),
				mcp.WithString("email", mcp.Description("New email")),
				mcp.WithString("phone", mcp.Description("New phone")),
				mcp.WithString("organization", mcp.Description("New organization")),
				mcp.WithString("title", mcp.Description("New job title")),
				mcp.WithString("note", mcp.Description("New note")),
				mcp.WithString("address", mcp.Description("New postal address. Plain text becomes the street component; pass vCard's 7-part form for full control: 'pobox;extended;street;city;region;postcode;country'")),
				mcp.WithString("birthday", mcp.Description("New birthday (YYYY-MM-DD)")),
				mcp.WithString("url", mcp.Description("New website URL")),
				mcp.WithString("nickname", mcp.Description("New nickname")),
				ip,
			),
			Handler: s.updateContact,
		},

		// ── nc_contacts_delete ──
		{
			Tool: mcp.NewTool("nc_contacts_delete",
				mcp.WithDescription("Delete a contact"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(true),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("addressbook", mcp.Description("Address book name (URI slug from nc_contacts_list_addressbooks, e.g. 'contacts')"), mcp.Required()),
				mcp.WithString("uid", mcp.Description("Contact UID (from nc_contacts_list)"), mcp.Required()),
				ip,
			),
			Handler: s.deleteContact,
		},

		// ── nc_contacts_create_addressbook ──
		{
			Tool: mcp.NewTool("nc_contacts_create_addressbook",
				mcp.WithDescription("Create a new address book"),
				mcp.WithReadOnlyHintAnnotation(false),
				mcp.WithDestructiveHintAnnotation(false),
				mcp.WithOpenWorldHintAnnotation(true),
				mcp.WithString("name", mcp.Description("Address book URL name"), mcp.Required()),
				mcp.WithString("display_name", mcp.Description("Display name"), mcp.Required()),
				ip,
			),
			Handler: s.createAddressbook,
		},
	}
}
