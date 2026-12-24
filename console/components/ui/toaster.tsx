"use client"

import * as React from "react"
import { Toast } from "@base-ui/react/toast"
import { CheckCircleIcon, XIcon } from "@phosphor-icons/react"

import { CUSTOM_EVENTS } from "@/lib/api"

const manager = Toast.createToastManager()

/** Says what a write did, once the server has answered. Errors stay beside their form. */
export function Toaster() {
  React.useEffect(() => {
    const show = (event: Event) => {
      const title = (event as CustomEvent<string>).detail
      // One save can take several requests. The id keeps them in one toast.
      manager.add({ id: title, title })
    }
    window.addEventListener(CUSTOM_EVENTS.ACTION_DONE, show)
    return () => window.removeEventListener(CUSTOM_EVENTS.ACTION_DONE, show)
  }, [])

  return (
    <Toast.Provider toastManager={manager} timeout={4000}>
      <Toast.Portal>
        <Toast.Viewport className="fixed right-4 bottom-18 z-[80] flex w-72 max-w-[calc(100vw-2rem)] flex-col gap-2 lg:right-6 lg:bottom-6">
          <Toasts />
        </Toast.Viewport>
      </Toast.Portal>
    </Toast.Provider>
  )
}

function Toasts() {
  const { toasts } = Toast.useToastManager()
  return toasts.map((toast) => (
    <Toast.Root
      key={toast.id}
      toast={toast}
      role="group"
      className="rounded-xl border border-border bg-popover text-popover-foreground shadow-lg transition-[opacity,translate] duration-180 data-ending-style:opacity-0 data-limited:hidden data-starting-style:translate-y-2 data-starting-style:opacity-0"
    >
      <Toast.Content className="flex items-center gap-2.5 py-1.5 pr-1.5 pl-3.5">
        <CheckCircleIcon
          className="size-4 shrink-0 text-emerald-500"
          aria-hidden="true"
        />
        <Toast.Title className="min-w-0 flex-1 text-sm font-medium" />
        <Toast.Close
          aria-label="Dismiss"
          className="flex size-8 shrink-0 items-center justify-center text-muted-foreground hover:bg-muted hover:text-foreground max-lg:size-11"
        >
          <XIcon className="size-4" />
        </Toast.Close>
      </Toast.Content>
    </Toast.Root>
  ))
}
