package dnb

import "encoding/xml"

// BlurbURLsForTest runs blurbURLs on the 856 fields given as XML.
func BlurbURLsForTest(fields string) []string {
	var r marcRecord
	_ = xml.Unmarshal([]byte("<record>"+fields+"</record>"), &r)
	return blurbURLs(&r)
}
