import SwiftUI

@main struct TapApp: App { var body: some Scene { WindowGroup { Counter() } } }

struct Counter: View {
    @State private var count = 0
    var body: some View {
        VStack(spacing: 24) {
            Text("Count \(count)").font(.largeTitle)
            Button("Add one") { count += 1 }.buttonStyle(.borderedProminent)
        }
    }
}
