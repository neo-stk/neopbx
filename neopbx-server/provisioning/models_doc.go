package provisioning

import (
	"fmt"
	"strconv"
	"strings"
)

// ModelsDocDir is where the models tables live, one file per vendor
// (docs/provisioning/<vendor>.md), so that two vendors never change the
// same generated file. cmd/phonedocs writes them from the catalog, and a
// test fails when a file is not what the catalog says.
const ModelsDocDir = "docs/provisioning"

// ModelsDocMarker is the first line of every generated file; phonedocs
// removes a generated file whose vendor is gone, and only such files.
const ModelsDocMarker = "<!-- written by `go run ./cmd/phonedocs` from provisioning/vendors, do not edit -->"

// ModelsDocs are the models tables by file name (<vendor>.md).
func ModelsDocs(c *Catalog) map[string]string {
	out := map[string]string{}
	for _, v := range c.Vendors() {
		out[v.ID+".md"] = VendorModelsMarkdown(v)
	}
	return out
}

// VendorModelsMarkdown is one vendor's file: its models in the vendor's
// order with what each can do.
func VendorModelsMarkdown(v *Vendor) string {
	var b strings.Builder
	b.WriteString(ModelsDocMarker + "\n")
	fmt.Fprintf(&b, "# %s models\n\n", v.Name)
	b.WriteString("Firmware is the firmware line the files are written for. Tested is the firmware a real phone of the\n")
	b.WriteString("model ran when NeoPBX set it up; a model without it is built from the vendor's documents alone. How\n")
	b.WriteString("NeoPBX provisions these phones: [provisioning.md](../provisioning.md).\n\n")
	b.WriteString("| Model | Family | Firmware | Lines | Keys | Expansion modules | Codecs | TLS | SRTP | Tested |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|\n")
	for _, m := range v.Models {
		firmware := ""
		if f := v.FirmwareLine(m.Firmware); f != nil {
			firmware = f.Name
		}
		expansion := ""
		if e := m.Expansion; e != nil {
			expansion = fmt.Sprintf("%d %s, %d keys each", e.Modules, e.Name, e.Keys)
		}
		if m.DECTHandsets > 0 {
			expansion = strings.TrimPrefix(expansion+fmt.Sprintf(", %d DECT handsets", m.DECTHandsets), ", ")
		}
		srtp, tested := "no", "no"
		if m.SRTP {
			srtp = "yes"
		}
		if m.TestedFirmware != "" {
			tested = m.TestedFirmware
		}
		keys := strconv.Itoa(m.LineKeys)
		if v.ID == "grandstream" && m.LineKeys > 0 && grandstreamDialects[m.Family].noKeys {
			keys += ", set on the phone only"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %s | %s | %s | %s | %s | %s |\n", m.Name, m.Family, firmware, m.Lines,
			keys, expansion, strings.Join(m.Codecs, ", "), strings.Join(m.TLSVersions, ", "), srtp, tested)
	}
	return b.String()
}
