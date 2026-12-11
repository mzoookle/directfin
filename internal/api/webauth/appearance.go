package webauth

import "net/http"

// EnableLibraryLanding is a startup-only setting. Configure the handler before
// serving requests. Isolated auth handlers retain their existing account landing.
func (h *Handler) EnableLibraryLanding() { h.landing = "/browse/" }

func (h *Handler) postLoginPath() string {
	if h.landing != "" {
		return h.landing
	}
	return sessionPath
}

const loginStyles = `:root{color-scheme:dark;background:#071426;color:#edf5ff;font:16px/1.5 system-ui,sans-serif}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;background:radial-gradient(ellipse at 85% 0%,#143762,transparent 65%),#071426}
.auth-card{width:min(100%,420px);padding:32px;border:1px solid #253e5b;border-radius:20px;background:#0d2036;box-shadow:0 18px 70px #0005}
.logo{display:block;width:216px;max-width:100%;height:auto;margin:auto}.tagline{color:#a4b6ce;text-align:center;font-size:13px;margin:8px 0 28px}
h1{font-size:24px;margin:0 0 20px}form{display:grid;gap:16px;margin-top:16px}label{display:grid;gap:6px;color:#b9cce4;font-size:14px}
input,button,a.primary{font:inherit;padding:12px;border:1px solid #385575;border-radius:9px}input{width:100%;background:#071426;color:#edf5ff}
button,a.primary{width:100%;color:#edf5ff;background:#152b43;cursor:pointer;text-align:center;text-decoration:none;display:block;font-weight:600}.primary{background:#06d6d4;color:#071426;border-color:#06d6d4}
button:hover{border-color:#5ce8f0}button:focus-visible,input:focus-visible,a:focus-visible{outline:2px solid #06d6d4;outline-offset:3px}.error{color:#ffc3c3;background:#491e2a;padding:12px;border-radius:8px}
.profile-card{width:min(100%,680px)}.profile-card section{border-top:1px solid #253e5b;margin-top:18px;padding-top:12px}.profile-card section h3{margin:0 0 8px}.profile-card button{margin:6px 0}.profile-card button:disabled{opacity:.5;cursor:not-allowed;border-color:#253e5b}.profile-card input[readonly]{color:#b9cce4}.profile-card a.primary{margin-top:16px}.profile-card h2{margin-top:32px;font-size:21px}
/* Account pages share login branding, but use the available desktop width. */
.profile-card{width:min(100%,1080px);min-width:0}.account-heading{display:flex;align-items:flex-start;justify-content:space-between;gap:20px;margin-bottom:20px}.account-heading h1{margin:0}.account-heading p{margin:6px 0;color:#a4b6ce;overflow-wrap:anywhere}.account-nav{display:flex;flex-wrap:wrap;gap:8px}.account-nav a{color:#b9e9f0;border:1px solid #385575;border-radius:8px;padding:9px 13px;text-decoration:none;white-space:nowrap}.account-nav a:hover{border-color:#5ce8f0}.profile-grid,.admin-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px;align-items:start}.profile-card section.account-panel{margin:0;padding:20px;border:1px solid #253e5b;border-radius:14px;background:#0a192c;min-width:0;overflow-wrap:anywhere}.account-panel h2,.account-panel h3{margin-top:0}.account-panel h2{margin-bottom:14px}.account-panel p{margin:8px 0 14px}.muted,.connection p{color:#a4b6ce;font-size:14px}.button-row{display:flex;gap:8px}.button-row button{flex:1;min-width:0;margin:0}.profile-card button.primary{background:#06d6d4;color:#071426;border-color:#06d6d4}.profile-card button.danger{background:#491e2a;color:#ffc3c3;border-color:#743e49}.connection.unavailable{opacity:.75}.state-active{color:#75e9c3}.state-disabled{color:#ffc3c3}.account-panel details{border-top:1px solid #253e5b;margin-top:12px;padding-top:12px}.account-panel summary{cursor:pointer;font-weight:600;color:#b9e9f0}.account-panel summary:focus-visible{outline:2px solid #06d6d4;outline-offset:3px}.notice{border:1px solid #25645c;background:#123631;padding:12px;border-radius:8px}.pagination{margin-top:20px}.copy-status{position:sticky;bottom:8px;margin:12px 0;color:#b9e9f0;background:#0d2036;border-radius:8px}.copy-status:not(:empty){padding:12px;border:1px solid #385575}
.admin-card input[type=checkbox]{width:auto;margin:0 8px 0 0;accent-color:#06d6d4}
@media(max-width:760px){.profile-grid,.admin-grid{grid-template-columns:minmax(0,1fr)}.account-heading{flex-direction:column}.profile-card{padding:20px}}
@media(max-width:480px){.auth-card{padding:20px}body{padding:12px}.button-row{flex-direction:column}.profile-card section.account-panel{padding:14px}}`

func serveLoginStyles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte(loginStyles))
	}
}
