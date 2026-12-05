package documents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"argus-harness/apps/api/internal/id"
	"argus-harness/apps/api/internal/storage"
)

type Service struct {
	r2 *storage.R2
}

type LineItem struct {
	Description string `json:"description"`
	Quantity    string `json:"quantity,omitempty"`
	UnitPrice   string `json:"unit_price,omitempty"`
	Amount      string `json:"amount"`
}

type CreateRequest struct {
	TenantID     string     `json:"tenant_id"`
	Kind         string     `json:"kind"` // "quote" | "receipt" | "invoice"
	Number       string     `json:"number"`
	BusinessName string     `json:"business_name"`
	LogoURL      string     `json:"logo_url"`
	CustomerName string     `json:"customer_name"`
	CustomerInfo string     `json:"customer_info"`
	IssuedDate   string     `json:"issued_date"`
	DueDate      string     `json:"due_date"`
	Currency     string     `json:"currency"`
	Items        []LineItem `json:"items"`
	Subtotal     string     `json:"subtotal"`
	Tax          string     `json:"tax"`
	Total        string     `json:"total"`
	Note         string     `json:"note"`
}

type CreateResult struct {
	DocumentID string `json:"document_id"`
	Number     string `json:"number"`
	Kind       string `json:"kind"`
	PDFURL     string `json:"pdf_url"`
	ObjectKey  string `json:"object_key"`
}

func NewService(r2 *storage.R2) *Service {
	return &Service{r2: r2}
}

func LoadSkill(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "quotation", "quote":
		return strings.TrimSpace(`
Skill: Quotation Design & Creation
1. Look up the user's goods, services, and prices from their Google Sheet using list_composio_tools + execute_composio_tool (check search_memory for category "catalogs" first to find the Sheet ID).
2. Check if the business logo is set in your context (business_logo_url). If it is empty, ask the user to upload or send their business logo before generating the final quote PDF.
3. Compute exact line-item amounts, subtotal, tax, and total in the business currency.
4. Call create_document_pdf with kind="quote", clear itemized descriptions, customer details, valid-until/due date, and note.
5. After creating the PDF, present it clearly. To email it, call draft_email with the PDF link in the body; the user reviews and sends it. Never call execute_composio_tool to send email.
`), nil
	case "receipt", "invoice":
		return strings.TrimSpace(`
Skill: Receipt & Invoice Design
1. Check customer and payment details from memory (search_memory) and Google Sheets pricing if needed.
2. Check if business_logo_url is set in your context; if missing, ask the user for their logo first.
3. Call create_document_pdf with kind="receipt" (or "invoice"), itemized lines, payment method/reference in note, and exact totals.
4. To email it, call draft_email with the PDF link in the body; the user reviews and sends it. Never call execute_composio_tool to send email.
`), nil
	default:
		return "", fmt.Errorf("unknown skill %q (available: quotation, receipt)", name)
	}
}

func (s *Service) CreatePDF(ctx context.Context, req CreateRequest) (CreateResult, error) {
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if req.Kind != "quote" && req.Kind != "receipt" && req.Kind != "invoice" {
		req.Kind = "quote"
	}
	if strings.TrimSpace(req.Number) == "" {
		prefix := "QUO"
		if req.Kind == "receipt" {
			prefix = "RCP"
		} else if req.Kind == "invoice" {
			prefix = "INV"
		}
		req.Number = fmt.Sprintf("%s-%d", prefix, time.Now().UTC().Unix()%100000)
	}
	if strings.TrimSpace(req.IssuedDate) == "" {
		req.IssuedDate = time.Now().UTC().Format("Jan 2, 2006")
	}

	htmlBody, err := renderHTML(req)
	if err != nil {
		return CreateResult{}, err
	}

	pdfBytes, err := htmlToPDF(ctx, htmlBody, req)
	if err != nil {
		return CreateResult{}, err
	}

	docID := id.New("doc")
	safeNum := strings.ReplaceAll(strings.ToLower(req.Number), " ", "-")
	objectKey := fmt.Sprintf("tenants/%s/documents/%s-%s.pdf", req.TenantID, safeNum, docID)

	pdfURL := ""
	if s.r2 != nil && s.r2.Configured() {
		uploadedURL, upErr := s.r2.Upload(ctx, objectKey, "application/pdf", pdfBytes)
		if upErr != nil {
			return CreateResult{}, upErr
		}
		pdfURL = uploadedURL
	}

	return CreateResult{
		DocumentID: docID,
		Number:     req.Number,
		Kind:       req.Kind,
		PDFURL:     pdfURL,
		ObjectKey:  objectKey,
	}, nil
}

var docTemplate = template.Must(template.New("document").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<style>
  * { box-sizing: border-box; }
  body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; color: #111827; margin: 0; padding: 48px; background: #ffffff; }
  .header { display: flex; justify-content: space-between; align-items: flex-start; border-bottom: 1px solid #e5e7eb; padding-bottom: 24px; margin-bottom: 32px; }
  .brand { display: flex; align-items: center; gap: 14px; }
  .brand img { max-height: 48px; max-width: 140px; object-fit: contain; border-radius: 8px; }
  .brand-name { font-size: 20px; font-weight: 700; letter-spacing: -0.02em; }
  .doc-meta { text-align: right; }
  .doc-title { font-size: 24px; font-weight: 700; text-transform: uppercase; letter-spacing: 0.04em; color: #111827; }
  .doc-num { font-size: 13px; color: #6b7280; margin-top: 4px; }
  .grid { display: flex; justify-content: space-between; margin-bottom: 32px; font-size: 13px; line-height: 1.6; }
  .label { color: #6b7280; font-size: 11px; text-transform: uppercase; letter-spacing: 0.05em; margin-bottom: 4px; }
  table { width: 100%; border-collapse: collapse; margin-bottom: 24px; font-size: 13px; }
  th { text-align: left; padding: 10px 8px; border-bottom: 2px solid #111827; font-size: 11px; text-transform: uppercase; letter-spacing: 0.05em; color: #4b5563; }
  th.right, td.right { text-align: right; }
  td { padding: 12px 8px; border-bottom: 1px solid #e5e7eb; }
  .totals { width: 280px; margin-left: auto; font-size: 13px; }
  .totals-row { display: flex; justify-content: space-between; padding: 6px 0; color: #4b5563; }
  .totals-row.grand { border-top: 2px solid #111827; margin-top: 8px; padding-top: 10px; font-size: 16px; font-weight: 700; color: #111827; }
  .note { margin-top: 36px; padding-top: 16px; border-top: 1px solid #e5e7eb; font-size: 12px; color: #6b7280; line-height: 1.5; }
</style>
</head>
<body>
  <div class="header">
    <div class="brand">
      {{if .LogoURL}}<img src="{{.LogoURL}}" alt="{{.BusinessName}}" />{{end}}
      <div class="brand-name">{{.BusinessName}}</div>
    </div>
    <div class="doc-meta">
      <div class="doc-title">{{.Kind}}</div>
      <div class="doc-num">#{{.Number}}</div>
    </div>
  </div>
  <div class="grid">
    <div>
      <div class="label">Prepared For</div>
      <div><strong>{{.CustomerName}}</strong></div>
      {{if .CustomerInfo}}<div>{{.CustomerInfo}}</div>{{end}}
    </div>
    <div style="text-align:right">
      <div class="label">Dates</div>
      <div>Issued: {{.IssuedDate}}</div>
      {{if .DueDate}}<div>Valid / Due: {{.DueDate}}</div>{{end}}
    </div>
  </div>
  <table>
    <thead>
      <tr>
        <th>Description</th>
        {{if .HasQty}}<th class="right">Qty</th>{{end}}
        <th class="right">Amount</th>
      </tr>
    </thead>
    <tbody>
      {{range .Items}}
      <tr>
        <td>{{.Description}}</td>
        {{if $.HasQty}}<td class="right">{{.Quantity}}</td>{{end}}
        <td class="right">{{.Amount}}</td>
      </tr>
      {{end}}
    </tbody>
  </table>
  <div class="totals">
    {{if .Subtotal}}<div class="totals-row"><span>Subtotal</span><span>{{.Subtotal}}</span></div>{{end}}
    {{if .Tax}}<div class="totals-row"><span>Tax</span><span>{{.Tax}}</span></div>{{end}}
    <div class="totals-row grand"><span>Total {{.Currency}}</span><span>{{.Total}}</span></div>
  </div>
  {{if .Note}}<div class="note">{{.Note}}</div>{{end}}
</body>
</html>`))

func renderHTML(req CreateRequest) (string, error) {
	hasQty := false
	for _, item := range req.Items {
		if strings.TrimSpace(item.Quantity) != "" {
			hasQty = true
			break
		}
	}
	data := struct {
		CreateRequest
		HasQty bool
	}{
		CreateRequest: req,
		HasQty:        hasQty,
	}
	var buf bytes.Buffer
	if err := docTemplate.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func htmlToPDF(ctx context.Context, htmlBody string, req CreateRequest) ([]byte, error) {
	if chromeBin := findBinary("chromium", "chromium-browser", "google-chrome"); chromeBin != "" {
		tmpDir, err := os.MkdirTemp("", "argus-pdf-*")
		if err == nil {
			defer os.RemoveAll(tmpDir)
			htmlPath := filepath.Join(tmpDir, "doc.html")
			pdfPath := filepath.Join(tmpDir, "doc.pdf")
			if os.WriteFile(htmlPath, []byte(htmlBody), 0o600) == nil {
				cmd := exec.CommandContext(ctx, chromeBin, "--headless", "--disable-gpu", "--no-sandbox", "--print-to-pdf="+pdfPath, "file://"+htmlPath)
				if cmd.Run() == nil {
					if data, readErr := os.ReadFile(pdfPath); readErr == nil && len(data) > 0 {
						return data, nil
					}
				}
			}
		}
	}

	if wkBin := findBinary("wkhtmltopdf"); wkBin != "" {
		cmd := exec.CommandContext(ctx, wkBin, "--quiet", "-", "-")
		cmd.Stdin = strings.NewReader(htmlBody)
		var out bytes.Buffer
		cmd.Stdout = &out
		if cmd.Run() == nil && out.Len() > 0 {
			return out.Bytes(), nil
		}
	}

	return buildFallbackPDF(req), nil
}

func findBinary(names ...string) string {
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// buildFallbackPDF produces a valid minimal single-page PDF 1.4 when no headless browser binary is installed.
func buildFallbackPDF(req CreateRequest) []byte {
	lines := []string{
		fmt.Sprintf("%s — %s #%s", req.BusinessName, strings.ToUpper(req.Kind), req.Number),
		fmt.Sprintf("Prepared for: %s %s", req.CustomerName, req.CustomerInfo),
		fmt.Sprintf("Issued: %s   Due: %s", req.IssuedDate, req.DueDate),
		"------------------------------------------------------------",
	}
	for _, item := range req.Items {
		lines = append(lines, fmt.Sprintf("%s  x%s  %s", item.Description, item.Quantity, item.Amount))
	}
	lines = append(lines, "------------------------------------------------------------")
	if req.Subtotal != "" {
		lines = append(lines, "Subtotal: "+req.Subtotal)
	}
	if req.Tax != "" {
		lines = append(lines, "Tax: "+req.Tax)
	}
	lines = append(lines, fmt.Sprintf("Total (%s): %s", req.Currency, req.Total))
	if req.Note != "" {
		lines = append(lines, "Note: "+req.Note)
	}

	var stream strings.Builder
	stream.WriteString("BT\n/F1 11 Tf\n50 750 Td\n16 TL\n")
	for _, line := range lines {
		escaped := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(line)
		stream.WriteString("(" + escaped + ") Tj T*\n")
	}
	stream.WriteString("ET\n")
	streamData := stream.String()

	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>\nendobj\n",
		"4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
		fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(streamData), streamData),
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, obj := range objs {
		offsets[i] = pdf.Len()
		pdf.WriteString(obj)
	}
	xrefOffset := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objs)+1))
	for _, off := range offsets {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset))
	if pdf.Len() == 0 {
		_ = errors.New("empty pdf")
	}
	return pdf.Bytes()
}
