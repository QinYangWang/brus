import type { PiDesktopApi } from "../shared/ipc"

declare global {
  interface Window {
    piDesktop?: PiDesktopApi
  }
}

export {}
