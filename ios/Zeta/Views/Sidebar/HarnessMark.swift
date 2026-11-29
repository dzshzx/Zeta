import SwiftUI

/// 会话行首固定宽度的工具图标：Claude Code 与 Antigravity 对等标出，活跃会话右下角带绿色活态点。
struct HarnessMark: View {
    let isAgy: Bool
    let live: Bool

    var body: some View {
        ZStack(alignment: .bottomTrailing) {
            glyph
                .stroke(
                    live ? AnyShapeStyle(.primary.opacity(0.85)) : AnyShapeStyle(.tertiary),
                    style: StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round)
                )
                .frame(width: 16, height: 16)
                .frame(width: 22, height: 22)
            if live {
                Circle()
                    .fill(.green)
                    .frame(width: 5.5, height: 5.5)
                    .padding(1.25)
                    .background(Color(uiColor: .secondarySystemGroupedBackground), in: .circle)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(isAgy ? "Antigravity" : "Claude Code")
    }

    private var glyph: AnyShape {
        isAgy ? AnyShape(AgyMarkShape()) : AnyShape(ClaudeMarkShape())
    }
}

private struct ClaudeMarkShape: Shape {
    func path(in rect: CGRect) -> Path {
        let scaleX = rect.width / 24
        let scaleY = rect.height / 24
        func point(_ posX: CGFloat, _ posY: CGFloat) -> CGPoint {
            CGPoint(x: rect.minX + posX * scaleX, y: rect.minY + posY * scaleY)
        }
        var path = Path()
        path.move(to: point(12, 3.5))
        path.addLine(to: point(12, 20.5))
        path.move(to: point(3.5, 12))
        path.addLine(to: point(20.5, 12))
        path.move(to: point(6, 6))
        path.addLine(to: point(18, 18))
        path.move(to: point(18, 6))
        path.addLine(to: point(6, 18))
        return path
    }
}

private struct AgyMarkShape: Shape {
    func path(in rect: CGRect) -> Path {
        let scaleX = rect.width / 24
        let scaleY = rect.height / 24
        func point(_ posX: CGFloat, _ posY: CGFloat) -> CGPoint {
            CGPoint(x: rect.minX + posX * scaleX, y: rect.minY + posY * scaleY)
        }
        var path = Path()
        path.move(to: point(4.5, 19.5))
        path.addCurve(to: point(12, 4.5), control1: point(7.4, 9.5), control2: point(9.6, 4.5))
        path.addCurve(to: point(19.5, 19.5), control1: point(14.4, 4.5), control2: point(16.6, 9.5))
        path.move(to: point(7.4, 14.4))
        path.addQuadCurve(to: point(16.6, 14.4), control: point(12, 11.4))
        return path
    }
}
