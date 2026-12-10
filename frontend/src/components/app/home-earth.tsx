import darkPoster from "@/assets/fofa-earth-dark.jpg"
import lightPoster from "@/assets/fofa-earth-light.jpg"

/** Optical positions of the three horizon beacon pulses on the static globe. */
const BEACONS = [
  { id: "west", left: "36%", top: "70%", delay: "0s" },
  { id: "center", left: "53%", top: "52%", delay: "1.1s" },
  { id: "east", left: "66%", top: "67%", delay: "2.2s" },
] as const

export function HomeEarth() {
  return (
    <div className="wb-home-earth" aria-hidden="true">
      <div className="wb-earth-frame">
        <img className="wb-earth-poster wb-earth-light" src={lightPoster} alt="" decoding="async" />
        <img className="wb-earth-poster wb-earth-dark" src={darkPoster} alt="" decoding="async" />
        {BEACONS.map(beacon => (
          <span
            key={beacon.id}
            className="wb-earth-pulse"
            style={{ left: beacon.left, top: beacon.top, animationDelay: beacon.delay }}
          />
        ))}
      </div>
    </div>
  )
}
