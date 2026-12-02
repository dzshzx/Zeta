import SwiftUI

/// 工具的图标：界面上按工具名区分的只有这一处（图标不随核心下发），不认识的工具用默认工具的。
enum HarnessIcon {
    case claude
    case agy

    init(_ harness: String) {
        self = harness == Harness.agy ? .agy : .claude
    }

    /// 和名字并排时用的系统图标（输入栏上切换工具的菜单）。
    var symbol: String {
        switch self {
        case .claude: "terminal"
        case .agy: "sparkles"
        }
    }
}

/// 会话行首固定宽度的工具图标：Claude Code 与 Antigravity 对等标出，活跃会话右下角带绿色活态点。
struct HarnessMark: View {
    @Environment(AppModel.self) private var model
    let harness: String
    /// 会话所在的设备：读那台的工具描述给读屏说名字
    let backend: String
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
        .accessibilityLabel(model.harness(harness, on: backend).names.title)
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
        if icon == .agy {
            path.move(to: point(4.5, 19.5))
            path.addCurve(to: point(12, 4.5), control1: point(7.4, 9.5), control2: point(9.6, 4.5))
            path.addCurve(to: point(19.5, 19.5), control1: point(14.4, 4.5), control2: point(16.6, 9.5))
            path.move(to: point(7.4, 14.4))
            path.addQuadCurve(to: point(16.6, 14.4), control: point(12, 11.4))
        } else {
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
