package itemtext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Item mirrors the subset of an OpenAI Responses input item needed for
// human-readable rendering. It intentionally lives outside core/agent so both
// L0 persistence and the L3 summary worker can use it without an import cycle.
type Item struct {
	Type             string        "json:\"type,omitempty\""
	ID               string        "json:\"id,omitempty\""
	Role             string        "json:\"role,omitempty\""
	Content          []Part        "json:\"content,omitempty\""
	Summary          []SummaryText "json:\"summary,omitempty\""
	EncryptedContent string        "json:\"encrypted_content,omitempty\""
	CallID           string        "json:\"call_id,omitempty\""
	Name             string        "json:\"name,omitempty\""
	Arguments        string        "json:\"arguments,omitempty\""
	Output           string        "json:\"output,omitempty\""
}

type Part struct {
	Type     string     "json:\"type,omitempty\""
	Text     string     "json:\"text,omitempty\""
	ImageURL string     "json:\"image_url,omitempty\""
	Detail   string     "json:\"detail,omitempty\""
	Filename string     "json:\"filename,omitempty\""
	AssetID  *uuid.UUID "json:\"asset_id,omitempty\""
	MimeType string     "json:\"mime_type,omitempty\""
}

type SummaryText struct {
	Type string "json:\"type,omitempty\""
	Text string "json:\"text,omitempty\""
}

// Parse decodes a persisted context_items.payload.
func Parse(payload []byte) (Item, error) {
	var item Item
	if err := json.Unmarshal(payload, &item); err != nil {
		return Item{}, err
	}
	return item, nil
}

// SearchText renders the text indexed by L3 detail search. Reasoning is never
// indexed: it is useful for summary generation but is not a searchable record.
func SearchText(itemType string, payload []byte) string {
	if itemType == "reasoning" {
		return ""
	}
	item, err := Parse(payload)
	if err != nil {
		return string(payload)
	}
	return render(item, false)
}

// ForSummary renders one item for the epoch work log. Unlike SearchText it
// includes the readable reasoning summary; encrypted_content is never decoded.
func ForSummary(itemType string, payload []byte) string {
	item, err := Parse(payload)
	if err != nil {
		return "[unparseable context item; payload omitted]"
	}
	if itemType == "reasoning" || item.Type == "reasoning" {
		if text := renderReasoning(item); text != "" {
			return text
		}
		return "[reasoning item; encrypted content omitted]"
	}
	return render(item, true)
}

func render(item Item, includeReasoning bool) string {
	switch item.Type {
	case "reasoning":
		if includeReasoning {
			return renderReasoning(item)
		}
		return ""
	case "function_call":
		args := strings.TrimSpace(item.Arguments)
		if pretty, ok := prettyJSON(args); ok {
			args = pretty
		}
		if item.Name == "" {
			return args
		}
		if args == "" {
			return item.Name
		}
		return item.Name + "\n" + args
	case "function_call_output":
		return item.Output
	case "message":
		return renderMessage(item)
	default:
		if item.Output != "" {
			return item.Output
		}
		if item.Arguments != "" {
			return item.Arguments
		}
		return renderMessage(item)
	}
}

func renderMessage(item Item) string {
	var parts []string
	for _, p := range item.Content {
		switch p.Type {
		case "input_text", "output_text", "text":
			if strings.TrimSpace(p.Text) != "" {
				parts = append(parts, p.Text)
			}
		case "input_image", "input_file":
			parts = append(parts, attachmentLabel(p))
		}
	}
	return strings.Join(parts, "\n")
}

func renderReasoning(item Item) string {
	var parts []string
	for _, s := range item.Summary {
		if strings.TrimSpace(s.Text) != "" {
			parts = append(parts, s.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func attachmentLabel(p Part) string {
	var meta []string
	if p.Filename != "" {
		meta = append(meta, "filename="+p.Filename)
	}
	if p.MimeType != "" {
		meta = append(meta, "mime_type="+p.MimeType)
	}
	if p.AssetID != nil {
		meta = append(meta, "asset_id="+p.AssetID.String())
	}
	if len(meta) == 0 {
		return "[attachment]"
	}
	return fmt.Sprintf("[attachment %s]", strings.Join(meta, " "))
}

func prettyJSON(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || !json.Valid([]byte(raw)) {
		return "", false
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(raw), "", "  "); err != nil {
		return "", false
	}
	return out.String(), true
}
