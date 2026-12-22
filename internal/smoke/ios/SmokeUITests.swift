import XCTest

final class SmokeUITests: XCTestCase {
    func testTouches() throws {
        let env = ProcessInfo.processInfo.environment
        let top = Double(env["TOP"] ?? "") ?? 0
        let app = XCUIApplication(bundleIdentifier: "com.example.smoke")
        app.activate()
        func at(_ x: Double, _ y: Double) -> XCUICoordinate {
            app.coordinate(withNormalizedOffset: .zero).withOffset(CGVector(dx: x, dy: top + y))
        }
        func shot(_ name: String) {
            sleep(1)
            if let dir = env["SHOTS"] {
                try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: "\(dir)/ios-\(name).png"))
            }
        }
        at(200, 28).tap()
        at(200, 72).tap()
        XCTAssert(app.keyboards.firstMatch.waitForExistence(timeout: 10), "the keyboard did not open")
        shot("keyboard")
        app.typeText("Hello You")
        app.typeText(XCUIKeyboardKey.delete.rawValue)
        shot("typed")
        for _ in 0..<2 {
            at(200, 440).press(forDuration: 0.02, thenDragTo: at(200, 200), withVelocity: .fast, thenHoldForDuration: 0)
        }
        shot("swiped")
        XCUIDevice.shared.orientation = .landscapeLeft
        sleep(1)
        shot("rotated")
        XCUIDevice.shared.orientation = .portrait
        sleep(1)
    }
}
