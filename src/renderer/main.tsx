import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { AgentWorkspace } from "@/components/agent-workspace/agent-workspace"
import { I18nProvider } from "@/i18n"
import "./index.css"

if (window.piDesktop) {
  const platform = window.env?.platform ?? window.piDesktop.platform
  document.documentElement.dataset.platform = platform
  document.body.classList.add(`platform-${platform}`)
  document.documentElement.dataset.fullscreen = "false"
  window.piDesktop.onFullscreenChange((fullscreen) => {
    document.documentElement.dataset.fullscreen = fullscreen ? "true" : "false"
  })
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <I18nProvider>
      <AgentWorkspace />
    </I18nProvider>
  </StrictMode>,
)
