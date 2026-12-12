import { act, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { Heartbeat } from "./heartbeat"
import { Transcript } from "./transcript"
import { emptyTranscript, type Pulse } from "@/lib/transcript"
import { useApp } from "@/store/app"

describe("Heartbeat", () => {
  afterEach(() => vi.useRealTimers())

  function pulse(partial: Partial<Pulse> = {}): Pulse {
    return { at: new Date().toISOString(), elapsedMs: 65000, agents: [], ...partial }
  }

  // The user's complaint that started this: a swarm that streams nothing looks
  // dead. The pulse is the proof it is not.
  it("shows the running worker count without elapsed time in user view", () => {
    render(<Heartbeat pulse={pulse()} receivedAt={Date.now()} workers={2} />)
    expect(screen.getByTestId("heartbeat")).toHaveTextContent(/^2 sub-agents running$/)
  })

  it("shows elapsed time and worker count in developer view", () => {
    useApp.setState({ transcriptMode: "developer" })
    render(<Heartbeat pulse={pulse()} receivedAt={Date.now()} workers={2} />)
    expect(screen.getByText(/Working for 1m 5s/)).toBeInTheDocument()
    expect(screen.getByText(/2 sub-agents running/)).toBeInTheDocument()
  })

  // A number that only moves every few seconds reads as a frozen screen, which
  // is the thing being fixed, so the clock ticks locally between pulses.
  it("keeps ticking between pulses in developer view", () => {
    useApp.setState({ transcriptMode: "developer" })
    vi.useFakeTimers()
    render(<Heartbeat pulse={pulse({ elapsedMs: 5000 })} receivedAt={Date.now()} workers={0} />)
    expect(screen.getByText(/Working for 5s/)).toBeInTheDocument()
    act(() => void vi.advanceTimersByTime(3000))
    expect(screen.getByText(/Working for 8s/)).toBeInTheDocument()
  })

  // The manager alone in one long model call has no sub-agents to count, and
  // that is exactly when the line matters most.
  it("drops the agent count when the manager is working alone", () => {
    render(<Heartbeat pulse={pulse()} receivedAt={Date.now()} workers={0} />)
    expect(screen.getByTestId("heartbeat")).toHaveTextContent(/^working…$/)
  })

  // A local model can take seconds to load before the first server pulse.
  // The submitted turn must look alive in the response area immediately.
  it("spins while running before the first pulse arrives", () => {
    render(<Heartbeat receivedAt={Date.now()} workers={0} />)
    expect(screen.getByTestId("heartbeat")).toBeVisible()
    expect(screen.getByText("working…")).toBeInTheDocument()
    expect(screen.getByTestId("heartbeat").querySelector(".animate-spin")).not.toBeNull()
  })
  it.each([true, false])("removes the running indicator on completion (with pulse=%s)", (hasPulse) => {
    const live = { ...emptyTranscript(), running: true, pulse: hasPulse ? pulse() : undefined }
    const view = render(<Transcript state={live} loaded onSelectAgent={() => {}} />)
    expect(screen.getByTestId("heartbeat")).toBeVisible()
    view.rerender(<Transcript state={{ ...live, running: false }} loaded onSelectAgent={() => {}} />)
    expect(screen.queryByTestId("heartbeat")).toBeNull()
    expect(screen.queryByText(/Working for/)).toBeNull()
  })
})
