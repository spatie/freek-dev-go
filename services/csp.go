package services

import (
	csp "github.com/spatie/laravel-csp-go"
	laravel "go.laravel.com"
)

type CSPPackage struct{}

func (CSPPackage) Register(app *laravel.Registrar) error {
	return csp.New(func(c *csp.Config) {
		c.Enabled = app.Env().Bool("BLOG_CSP_REPORT_ONLY", false)
		c.NonceEnabled = false
		c.Policy = csp.PolicyConfig{}
		c.ReportURI, c.ReportTo, c.ReportOnlyURI, c.ReportOnlyTo = "", "", "", ""
		c.ReportingEndpoints = nil
		c.ReportOnly = csp.PolicyConfig{Presets: []csp.Preset{csp.PresetFunc(func(p *csp.Policy, _ string) error {
			return p.Add(csp.Default, csp.Self).Add(csp.Object, csp.None).Add(csp.Base, csp.Self).
				Add(csp.Img, csp.Self, "https:", "data:").Add(csp.Style, csp.Self, csp.UnsafeInline, "https:").
				Add(csp.Font, csp.Self, "https:").Add(csp.Frame, "https:").Err()
		})}}
	}).Register(app)
}
