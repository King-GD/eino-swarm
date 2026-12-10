import { render } from "@testing-library/react"
import { describe, expect, it } from "vitest"
import { HomeEarth } from "./home-earth"

describe("HomeEarth", () => {
  it("renders the decorative static globe and lightweight CSS pulse beacons", () => {
    const { container } = render(<HomeEarth />)
    const root = container.querySelector(".wb-home-earth")
    expect(root).toHaveAttribute("aria-hidden", "true")
    expect(root?.querySelector(".wb-earth-frame")).not.toBeNull()
    expect(root?.querySelector("img")).toBeNull()
    expect(container.querySelectorAll(".wb-earth-pulse")).toHaveLength(3)
  })
})
