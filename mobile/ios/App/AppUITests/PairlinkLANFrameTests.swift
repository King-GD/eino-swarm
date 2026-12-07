import Foundation
import XCTest

final class PairlinkLANFrameTests: XCTestCase {
    func testSmallAndLargeRepliesUseTheSameFraming() throws {
        for length in [1, 13_000, 18_000, PairlinkLANFrame.maxSize] {
            let payload = Data((0..<length).map(UInt8.init(truncatingIfNeeded:)))
            let encoded = try XCTUnwrap(PairlinkLANFrame.encode(payload.base64EncodedString()))
            let header = Data(encoded.prefix(PairlinkLANFrame.headerSize))
            XCTAssertEqual(PairlinkLANFrame.payloadSize(header), length)
            XCTAssertEqual(Data(encoded.dropFirst(PairlinkLANFrame.headerSize)), payload)
        }
    }

    func testInvalidLengthCannotAllocateABody() {
        for header in [Data(), Data([0, 0, 1]), Data([0, 0, 0, 0]), Data([0, 1, 0, 0]),
                       Data([255, 255, 255, 255]), Data([0, 0, 0, 1, 0])] {
            XCTAssertNil(PairlinkLANFrame.payloadSize(header))
        }
        let oversized = Data(repeating: 0, count: PairlinkLANFrame.maxSize + 1)
        XCTAssertNil(PairlinkLANFrame.encode(oversized.base64EncodedString()))
        XCTAssertNil(PairlinkLANFrame.encode(""))
        XCTAssertNil(PairlinkLANFrame.encode("!!!!"))
    }
}
