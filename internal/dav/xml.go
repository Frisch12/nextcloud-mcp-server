package dav

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// ── WebDAV/CalDAV XML Request Builders ──

func BuildPropfindBody(props ...string) string {
	var b strings.Builder
	for _, p := range props {
		fmt.Fprintf(&b, "<%s/>", p)
	}
	propXML := b.String()
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns" xmlns:nc="http://nextcloud.org/ns" xmlns:cs="http://calendarserver.org/ns/" xmlns:cal="urn:ietf:params:xml:ns:caldav" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:prop>%s</d:prop>
</d:propfind>`, propXML)
}

// BuildCalendarQueryBody builds a calendar-query REPORT. When a time range is
// given, the server is asked to expand recurrence rules (RFC 4791 §9.6.5) so
// each occurrence arrives as its own component with a concrete DTSTART inside
// the window. Without expand, a weekly series matches the filter but is
// returned as its master component — with a DTSTART that may lie far in the
// past.
func BuildCalendarQueryBody(compType string, timeRange *TimeRange) string {
	var timeFilter, calendarData string
	if timeRange != nil {
		timeFilter = fmt.Sprintf(`<cal:time-range start="%s" end="%s"/>`, timeRange.Start, timeRange.End)
		calendarData = fmt.Sprintf(`<cal:calendar-data><cal:expand start="%s" end="%s"/></cal:calendar-data>`,
			timeRange.Start, timeRange.End)
	} else {
		calendarData = `<cal:calendar-data/>`
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<cal:calendar-query xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">
  <d:prop>
    <d:getetag/>
    %s
  </d:prop>
  <cal:filter>
    <cal:comp-filter name="VCALENDAR">
      <cal:comp-filter name="%s">%s</cal:comp-filter>
    </cal:comp-filter>
  </cal:filter>
</cal:calendar-query>`, calendarData, compType, timeFilter)
}

func BuildMkcalendarBody(displayName, description, color string) string {
	var props string
	if displayName != "" {
		props += fmt.Sprintf("<d:displayname>%s</d:displayname>", xmlEscape(displayName))
	}
	if description != "" {
		props += fmt.Sprintf("<cal:calendar-description>%s</cal:calendar-description>", xmlEscape(description))
	}
	if color != "" {
		props += fmt.Sprintf(`<x1:calendar-color xmlns:x1="http://apple.com/ns/ical/">%s</x1:calendar-color>`, xmlEscape(color))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<cal:mkcalendar xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">
  <d:set>
    <d:prop>%s</d:prop>
  </d:set>
</cal:mkcalendar>`, props)
}

func BuildSearchBody(scope string, conditions string, limit int) string {
	var limitXML string
	if limit > 0 {
		limitXML = fmt.Sprintf(`<d:limit><d:nresults>%d</d:nresults></d:limit>`, limit)
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<d:searchrequest xmlns:d="DAV:" xmlns:oc="http://owncloud.org/ns">
  <d:basicsearch>
    <d:select>
      <d:prop>
        <d:displayname/>
        <d:getcontenttype/>
        <d:getcontentlength/>
        <d:getlastmodified/>
        <oc:fileid/>
        <oc:favorite/>
      </d:prop>
    </d:select>
    <d:from>
      <d:scope>
        <d:href>%s</d:href>
        <d:depth>infinity</d:depth>
      </d:scope>
    </d:from>
    <d:where>%s</d:where>
    <d:orderby/>
    %s
  </d:basicsearch>
</d:searchrequest>`, xmlEscape(scope), conditions, limitXML)
}

func BuildSearchNameCondition(pattern string) string {
	return fmt.Sprintf(`<d:like><d:prop><d:displayname/></d:prop><d:literal>%s</d:literal></d:like>`, xmlEscape(pattern))
}

func BuildSearchMimeCondition(mimeType string) string {
	return fmt.Sprintf(`<d:like><d:prop><d:getcontenttype/></d:prop><d:literal>%s</d:literal></d:like>`, xmlEscape(mimeType))
}

func BuildSearchFavoriteCondition() string {
	return `<d:eq><d:prop><oc:favorite/></d:prop><d:literal>1</d:literal></d:eq>`
}

func BuildMkcolAddressbookBody(displayName string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<d:mkcol xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:set>
    <d:prop>
      <d:resourcetype>
        <d:collection/>
        <card:addressbook/>
      </d:resourcetype>
      <d:displayname>%s</d:displayname>
    </d:prop>
  </d:set>
</d:mkcol>`, xmlEscape(displayName))
}

func xmlEscape(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ── WebDAV Multistatus Response Parsing ──

type TimeRange struct {
	Start string
	End   string
}

type Multistatus struct {
	XMLName   xml.Name   `xml:"multistatus"`
	Responses []Response `xml:"response"`
}

type Response struct {
	Href     string     `xml:"href"`
	Propstat []Propstat `xml:"propstat"`
}

type Propstat struct {
	Prop   Prop   `xml:"prop"`
	Status string `xml:"status"`
}

type Prop struct {
	DisplayName   string       `xml:"displayname"`
	ContentType   string       `xml:"getcontenttype"`
	ContentLength string       `xml:"getcontentlength"`
	LastModified  string       `xml:"getlastmodified"`
	Etag          string       `xml:"getetag"`
	CalendarData  string       `xml:"calendar-data"`
	AddressData   string       `xml:"address-data"`
	FileID        string       `xml:"fileid"`
	Favorite      string       `xml:"favorite"`
	ResourceType  ResourceType `xml:"resourcetype"`
	CalendarColor string       `xml:"calendar-color"`
}

type ResourceType struct {
	Collection  *struct{} `xml:"collection"`
	Calendar    *struct{} `xml:"calendar"`
	Addressbook *struct{} `xml:"addressbook"`
}

func ParseMultistatus(data []byte) (*Multistatus, error) {
	var ms Multistatus
	if err := xml.Unmarshal(data, &ms); err != nil {
		return nil, fmt.Errorf("parse multistatus: %w", err)
	}
	return &ms, nil
}

// ExtractPropOK returns the first Prop from a propstat with a 200 status.
func ExtractPropOK(r Response) *Prop {
	for _, ps := range r.Propstat {
		if strings.Contains(ps.Status, "200") {
			return &ps.Prop
		}
	}
	return nil
}
