package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const recoveryMessageLimit = 2048

// recoveryPresentationBlank is the native snapshot status for a flat window.
// The same number is what presentedFrameStatus returns to ScreenCaptureKit.
const recoveryPresentationBlank = 6

// errPresentedFrameBlank is the on-screen frame, not a failed capture.
// A missing, hidden, or refused sample must not use this error.
var errPresentedFrameBlank = errors.New("presented frame is blank")

const (
	presentationGridX      = 8
	presentationGridY      = 6
	presentationContrast   = 48
	presentationMinOpaque  = 64
	presentationCellOpaque = 4
)

func validRecoveryMessage(expected, session string, generation int, challenge, message string, origin *application.OriginInfo) bool {
	if origin == nil || !origin.IsMainFrame || !sameDirectoryOrigin(expected, origin.Origin) ||
		(origin.TopOrigin != "" && !sameDirectoryOrigin(expected, origin.TopOrigin)) || len(message) > recoveryMessageLimit {
		return false
	}
	var receipt struct {
		Type       string `json:"type"`
		Session    string `json:"session"`
		Generation int    `json:"generation"`
		Challenge  string `json:"challenge"`
	}
	return json.Unmarshal([]byte(message), &receipt) == nil && receipt.Type == "zwai:recovery" &&
		receipt.Session == session && receipt.Generation == generation && receipt.Challenge == challenge && challenge != ""
}

func presentationCellBounds(width, height, cx, cy int) (x0, y0, x1, y1 int) {
	x0 = cx * width / presentationGridX
	x1 = (cx + 1) * width / presentationGridX
	y0 = cy * height / presentationGridY
	y1 = (cy + 1) * height / presentationGridY
	return
}

func presentationLuma(red, green, blue byte) int {
	return (54*int(red) + 183*int(green) + 19*int(blue)) >> 8
}

func histogramMedian(hist *[256]int, count int) int {
	target := count / 2
	seen := 0
	median := 0
	for luma, n := range hist {
		seen += n
		if seen > target {
			median = luma
			break
		}
	}
	return median
}

func histogramOutliers(hist *[256]int, median int) int {
	outliers := 0
	for luma, n := range hist {
		delta := luma - median
		if delta < 0 {
			delta = -delta
		}
		if delta >= presentationContrast {
			outliers += n
		}
	}
	return outliers
}

// presentedFrameBlank reports a window whose body is one flat colour.
// The top band holds the native window controls, so it cannot prove
// that the rest of the window has anything to read. A cell counts when its
// own pixels contain real contrast, or when its colour differs from another
// body cell. Faint rules and a few specks stay under that floor. Too little
// opaque sample is unknown, not a blank frame.
func presentedFrameBlank(pixels []byte, width, height int) bool {
	blank, _ := frameBody(pixels, width, height)
	return blank
}

func frameBody(pixels []byte, width, height int) (blank, known bool) {
	if width < presentationGridX*4 || height < presentationGridY*4 || len(pixels) != width*height*4 {
		return false, false
	}
	hist := make([][256]int, presentationGridY*presentationGridX)
	counts := make([]int, presentationGridY*presentationGridX)
	opaque := 0
	for y := 0; y < height; y++ {
		cy := y * presentationGridY / height
		if cy == 0 {
			continue
		}
		for x := 0; x < width; x++ {
			i := (y*width + x) * 4
			if pixels[i+3] < 240 {
				continue
			}
			cx := x * presentationGridX / width
			slot := cy*presentationGridX + cx
			hist[slot][presentationLuma(pixels[i], pixels[i+1], pixels[i+2])]++
			counts[slot]++
			opaque++
		}
	}
	if opaque < presentationMinOpaque {
		return false, false
	}
	minMedian, maxMedian, usable := 255, 0, 0
	for cy := 1; cy < presentationGridY; cy++ {
		for cx := 0; cx < presentationGridX; cx++ {
			slot := cy*presentationGridX + cx
			if counts[slot] < presentationCellOpaque {
				continue
			}
			median := histogramMedian(&hist[slot], counts[slot])
			if histogramOutliers(&hist[slot], median) >= presentationCellOpaque {
				return false, true
			}
			if usable == 0 || median < minMedian {
				minMedian = median
			}
			if usable == 0 || median > maxMedian {
				maxMedian = median
			}
			usable++
		}
	}
	return usable > 0 && maxMedian-minMedian < presentationContrast, usable > 0
}

func presentedSampleStatus(pixels []byte, width, height int) int {
	if width < 1 || height < 1 || width > 4096 || height > 4096 {
		return 0
	}
	need := int64(width) * int64(height) * 4
	if need != int64(len(pixels)) {
		return 0
	}
	if presentedFrameBlank(pixels, width, height) {
		return recoveryPresentationBlank
	}
	return 0
}

var errRecoveryPaintMismatch = errors.New("snapshot lacks current challenge pixels or readable content")

func recoveryPaintCode(challenge string) string {
	digest := sha256.Sum256([]byte(challenge))
	var bits [128]byte
	for index := range bits {
		bits[index] = '0' + (digest[index/8] >> (7 - index%8) & 1)
	}
	return string(bits[:])
}

func matchesRecoveryPaint(challenge string, pixels []byte) bool {
	code := recoveryPaintCode(challenge)
	if challenge == "" || len(pixels) != len(code)*8 {
		return false
	}
	matched := 0
	for index, bit := range code {
		pair := pixels[index*8 : index*8+8]
		if pair[3] < 240 || pair[7] < 240 {
			continue
		}
		difference := (int(pair[0]) - int(pair[2])) - (int(pair[4]) - int(pair[6]))
		if bit == '1' && difference >= 2 || bit == '0' && difference <= -2 {
			matched++
		}
	}
	return matched >= 112
}

func recoveryProbeScript(expected, session string, generation int, challenge string, document int) string {
	payload, _ := json.Marshal(map[string]any{"type": "zwai:recovery", "session": session, "generation": generation, "challenge": challenge, "document": document})
	origin, _ := json.Marshal(expected)
	return fmt.Sprintf(`(()=>{if(location.origin!==%s)return;const p=%s;const owner=window.__zwaiRecoveryDocument;if(owner&&owner.session===p.session&&owner.generation===p.generation&&owner.document!==p.document)return;window.__zwaiRecoveryDocument={session:p.session,generation:p.generation,document:p.document};if(!document.getElementById("root")?.firstElementChild)return;
const send=window._wails?.invoke?.bind(window._wails)||window.webkit?.messageHandlers?.external?.postMessage?.bind(window.webkit.messageHandlers.external)||window.chrome?.webview?.postMessage?.bind(window.chrome.webview);if(!send)return;
const previous=window.__zwaiRecoveryLocationBridge;if(!previous||previous.session!==p.session||previous.generation!==p.generation||previous.document!==p.document){if(previous)window.removeEventListener("zwai:recovery-location",previous.publish);const publish=()=>{const a=window.__zwaiRecoveryAttribution||{};send(JSON.stringify({type:"zwai:recovery-location",session:p.session,generation:p.generation,document:p.document,thread_id:typeof a.thread_id==="string"?a.thread_id:"",turn_id:typeof a.turn_id==="string"?a.turn_id:"",project_id:typeof a.project_id==="string"?a.project_id:"",draft_key:typeof a.draft_key==="string"?a.draft_key:""}));};window.__zwaiRecoveryLocationBridge={session:p.session,generation:p.generation,document:p.document,publish};window.addEventListener("zwai:recovery-location",publish);publish();}
if(!window.__zwaiNativeRuntimeReady){send("wails:runtime:ready");window.__zwaiNativeRuntimeReady=true;}
const code="%s";
let edge=document.getElementById("zwai-paint");
if(!edge){
  edge=document.createElement("canvas");
  edge.id="zwai-paint";
  edge.inert=true;
  edge.setAttribute("aria-hidden","true");
  edge.width=code.length*2;
  edge.height=1;
  edge.style.cssText="all:initial;position:fixed;top:0;left:0;width:100%%;height:3px;transform-origin:top left;pointer-events:none;image-rendering:pixelated;z-index:2147483647;forced-color-adjust:none";
  if(edge.showPopover)edge.popover="manual";
  document.documentElement.appendChild(edge);
}
const viewport=window.visualViewport;
if(viewport)edge.style.transform="translate("+viewport.offsetLeft+"px,"+viewport.offsetTop+"px) scale("+1/viewport.scale+")";
const brush=edge.getContext("2d");
brush.clearRect(0,0,edge.width,1);
for(let index=0;index<code.length;index++){
  const first=index*2+Number(code[index]);
  brush.fillStyle="#0000ff02";
  brush.fillRect(first,0,1,1);
  brush.fillStyle="#ff000002";
  brush.fillRect(first^1,0,1,1);
}
if(edge.showPopover){
  if(edge.matches(":popover-open"))edge.hidePopover();
  edge.showPopover();
}
requestAnimationFrame(()=>requestAnimationFrame(()=>{const a=window.__zwaiRecoveryAttribution||{};send(JSON.stringify({...p,thread_id:typeof a.thread_id==="string"?a.thread_id:"",turn_id:typeof a.turn_id==="string"?a.turn_id:"",project_id:typeof a.project_id==="string"?a.project_id:"",draft_key:typeof a.draft_key==="string"?a.draft_key:""}));}));})();`, origin, string(payload), recoveryPaintCode(challenge))
}
