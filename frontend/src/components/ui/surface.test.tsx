import { render, screen } from "@testing-library/react"
import { expect, it } from "vitest"

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./dropdown-menu"
import { SurfaceProvider } from "./surface"

function Menu() {
  return (
    <DropdownMenu open>
      <DropdownMenuTrigger>Open</DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem>Item</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// Settings restyles its menus, which Radix portals to <body>. Without this
// stamp the rule either misses them or, as before, restyles every menu in the
// app while Settings is open.
it("stamps a portaled menu with the surface that opened it", () => {
  render(<SurfaceProvider value="settings"><Menu /></SurfaceProvider>)
  expect(screen.getByRole("menu")).toHaveAttribute("data-surface", "settings")
})

it("leaves menus opened outside a surface unmarked", () => {
  render(<Menu />)
  expect(screen.getByRole("menu")).not.toHaveAttribute("data-surface")
})
