import { render } from "@testing-library/react"
import { describe, expect, it } from "vitest"
import { HomeEarth } from "./home-earth"

describe("HomeEarth", () => {
  it("renders the decorative static globe and lightweight CSS pulse beacons", () => {
    const { container } = render(<HomeEarth />)
    const root = container.querySelector(".wb-home-earth")
    expect(root).toHaveAttribute("aria-hidden", "true")
    const posters = container.querySelectorAll("img.wb-earth-poster")
    expect(posters).toHaveLength(2)
    posters.forEach(img => expect(img).toHaveAttribute("alt", ""))
    expect(container.querySelector("img.wb-earth-light")).not.toBeNull()
    expect(container.querySelector("img.wb-earth-dark")).not.toBeNull()
    expect(container.querySelectorAll(".wb-earth-pulse")).toHaveLength(3)
  })
})
