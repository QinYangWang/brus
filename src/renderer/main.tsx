import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { AgentWorkspace } from "@/components/agent-workspace/agent-workspace"
import { I18nProvider } from "@/i18n"
import "./index.css"

if (window.piDesktop) {
  document.documentElement.dataset.platform = window.piDesktop.platform
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <I18nProvider>
      <AgentWorkspace />
    </I18nProvider>
  </StrictMode>,
)
