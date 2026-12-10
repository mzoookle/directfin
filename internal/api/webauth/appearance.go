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
@media(max-width:480px){.auth-card{padding:24px}body{padding:16px}}`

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
