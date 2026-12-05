import SwiftUI

/// 工具的图标：界面上按工具名区分的只有这一处（图标不随核心下发），不认识的工具用默认工具的。
enum HarnessIcon {
    case claude
    case agy
    case codex

    init(_ harness: String) {
        switch harness {
        case Harness.agy: self = .agy
        case Harness.codex: self = .codex
        default: self = .claude
        }
    }

    /// 和名字并排时用的系统图标（输入栏上切换工具的菜单）。
    var symbol: String {
        switch self {
        case .claude: "terminal"
        case .agy: "sparkles"
        case .codex: "chevron.left.forwardslash.chevron.right"
        }
    }
}

/// 会话行首固定宽度的工具图标：各工具对等标出，活跃会话右下角带绿色活态点。
struct HarnessMark: View {
    let harness: String
    /// 读屏说的工具名（那台设备工具描述里的 names.title），由父视图取好传进来，图标本身不订阅状态
    let title: String
    let live: Bool

    var body: some View {
        ZStack(alignment: .bottomTrailing) {
            ZStack(alignment: .bottomTrailing) {
                HarnessGlyphShape(icon: HarnessIcon(harness))
                    .stroke(
                        live ? AnyShapeStyle(.primary.opacity(0.85)) : AnyShapeStyle(.tertiary),
                        style: StrokeStyle(lineWidth: 1.5, lineCap: .round, lineJoin: .round)
                    )
                    .frame(width: 16, height: 16)
                    .frame(width: 22, height: 22)
                if live {
                    Circle()
                        .frame(width: 8, height: 8)
                        .blendMode(.destinationOut)
                }
            }
            .compositingGroup()
            if live {
                Circle()
                    .fill(.green)
                    .frame(width: 5.5, height: 5.5)
                    .padding(1.25)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(title)
    }
}

private struct HarnessGlyphShape: Shape {
    let icon: HarnessIcon

    func path(in rect: CGRect) -> Path {
        let scaleX = rect.width / 24
        let scaleY = rect.height / 24
        func point(_ posX: CGFloat, _ posY: CGFloat) -> CGPoint {
            CGPoint(x: rect.minX + posX * scaleX, y: rect.minY + posY * scaleY)
        }
        var path = Path()
        switch icon {
        case .agy:
            path.move(to: point(4.5, 19.5))
            path.addCurve(to: point(12, 4.5), control1: point(7.4, 9.5), control2: point(9.6, 4.5))
            path.addCurve(to: point(19.5, 19.5), control1: point(14.4, 4.5), control2: point(16.6, 9.5))
            path.move(to: point(7.4, 14.4))
            path.addQuadCurve(to: point(16.6, 14.4), control: point(12, 11.4))
        case .codex:
            path.move(to: point(12, 3.5))
            path.addLine(to: point(19.4, 7.75))
            path.addLine(to: point(19.4, 16.25))
            path.addLine(to: point(12, 20.5))
            path.addLine(to: point(4.6, 16.25))
            path.addLine(to: point(4.6, 7.75))
            path.closeSubpath()
            path.move(to: point(8.5, 9.5))
            path.addLine(to: point(11.5, 12))
            path.addLine(to: point(8.5, 14.5))
            path.move(to: point(12.8, 14.5))
            path.addLine(to: point(15.5, 14.5))
        case .claude:
            path.move(to: point(12, 3.5))
            path.addLine(to: point(12, 20.5))
            path.move(to: point(3.5, 12))
            path.addLine(to: point(20.5, 12))
            path.move(to: point(6, 6))
            path.addLine(to: point(18, 18))
            path.move(to: point(18, 6))
            path.addLine(to: point(6, 18))
        }
        return path
    }
}
