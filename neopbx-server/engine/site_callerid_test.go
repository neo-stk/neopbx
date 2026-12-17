package engine

import "testing"

// The emergency caller ID of a phone at a site (#1859): the device's,
// then the extension's (at a site with its own country only when the
// extension belongs to the site's department), then the site's, then the
// department's, then the server's. The source says which one it was.
func TestASitesEmergencyCallerIDComesAfterTheExtensionsAndBeforeTheDepartments(t *testing.T) {
	r := &Routing{Plan: germany(t),
		Emergency:           EmergencyRoute{CallerID: "+493023125000"},
		DepartmentEmergency: map[string]EmergencyRoute{"d1": {CallerID: "+493023125100"}, "d2": {TrunkID: "2", CallerID: "+493023125200"}},
	}
	const site = "+493023125900"
	for _, c := range []struct {
		name         string
		u            Extension
		dev          Device
		want, source string
	}{
		{"the device's own", Extension{DepartmentID: "d1", EmergencyCallerID: "+493023125111"},
			Device{AtSite: true, EmergencyDepartment: "d1", EmergencyCallerID: "+493023125222", SiteEmergencyCallerID: site}, "+493023125222", CallerIDFromDevice},
		{"the extension's", Extension{DepartmentID: "d1", EmergencyCallerID: "+493023125111"},
			Device{AtSite: true, EmergencyDepartment: "d1", SiteEmergencyCallerID: site}, "+493023125111", CallerIDFromExtension},
		{"the site's before the department's", Extension{DepartmentID: "d1"},
			Device{AtSite: true, EmergencyDepartment: "d1", SiteEmergencyCallerID: site}, site, CallerIDFromSite},
		{"the department's without a site number", Extension{DepartmentID: "d1"},
			Device{AtSite: true, EmergencyDepartment: "d1"}, "+493023125100", CallerIDFromDepartment},
		{"the server's at a site of no department", Extension{DepartmentID: "d3"},
			Device{AtSite: true}, "+493023125000", CallerIDFromServer},
		{"the site's for a visitor from a department with its own line", Extension{DepartmentID: "d2", EmergencyCallerID: "+493023125111"},
			Device{AtSite: true, EmergencyDepartment: "d1", SiteEmergencyCallerID: site}, site, CallerIDFromSite},
		{"the site's in its own country", Extension{DepartmentID: "d1"},
			Device{AtSite: true, Country: "AT", EmergencyDepartment: "d1", SiteEmergencyCallerID: site}, site, CallerIDFromSite},
		{"the extension's in its own country, same department", Extension{DepartmentID: "d1", EmergencyCallerID: "+493023125111"},
			Device{AtSite: true, Country: "AT", EmergencyDepartment: "d1", SiteEmergencyCallerID: site}, "+493023125111", CallerIDFromExtension},
		{"not the extension's of another department in the site's own country", Extension{DepartmentID: "d2", EmergencyCallerID: "+493023125111"},
			Device{AtSite: true, Country: "AT", EmergencyDepartment: "d1", SiteEmergencyCallerID: site}, site, CallerIDFromSite},
		{"never the server's in the site's own country", Extension{DepartmentID: "d3"},
			Device{AtSite: true, Country: "AT", EmergencyDepartment: "d3"}, "", ""},
		{"no site number at no site", Extension{DepartmentID: "d1"},
			Device{SiteEmergencyCallerID: site}, "+493023125100", CallerIDFromDepartment},
	} {
		got, source := r.EmergencyCallerIDSource(c.u, c.dev)
		if got != c.want || source != c.source {
			t.Errorf("%s: %q from %q, want %q from %q", c.name, got, source, c.want, c.source)
		}
		if r.EmergencyCallerID(c.u, c.dev) != got {
			t.Errorf("%s: EmergencyCallerID differs from its source", c.name)
		}
	}
}
