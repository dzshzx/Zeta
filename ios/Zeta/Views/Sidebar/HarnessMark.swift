import SwiftUI

/// 工具的图标：界面上按工具名区分的只有这一处（图标不随核心下发，路径与 Android ZetaIcons.kt、Windows icons/harness-*.svg 一致），不认识的工具用默认工具的。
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

    /// 实心图标用 fill，线条图标用 stroke。
    var isFilled: Bool {
        switch self {
        case .claude, .agy: true
        case .codex: false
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
        let icon = HarnessIcon(harness)
        let style = live ? AnyShapeStyle(.primary.opacity(0.85)) : AnyShapeStyle(.tertiary)
        Group {
            if live {
                ZStack(alignment: .bottomTrailing) {
                    ZStack(alignment: .bottomTrailing) {
                        glyphView(icon: icon, style: style)
                        Circle()
                            .frame(width: 8, height: 8)
                            .blendMode(.destinationOut)
                    }
                    .compositingGroup()
                    Circle()
                        .fill(.green)
                        .frame(width: 5.5, height: 5.5)
                        .padding(1.25)
                }
            } else {
                glyphView(icon: icon, style: style)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(title)
    }

    @ViewBuilder
    private func glyphView(icon: HarnessIcon, style: AnyShapeStyle) -> some View {
        Group {
            if icon.isFilled {
                HarnessGlyphShape(icon: icon).fill(style)
            } else {
                HarnessGlyphShape(icon: icon).stroke(
                    style,
                    style: StrokeStyle(lineWidth: 1.6, lineCap: .round, lineJoin: .round)
                )
            }
        }
        .frame(width: 16, height: 16)
        .frame(width: 22, height: 22)
    }
}

private struct HarnessGlyphShape: Shape {
    let icon: HarnessIcon

    func path(in rect: CGRect) -> Path {
        let base: Path = switch icon {
        case .agy: Self.agyPath
        case .codex: Self.codexPath
        case .claude: Self.claudePath
        }
        let transform = CGAffineTransform(translationX: rect.minX, y: rect.minY)
            .scaledBy(x: rect.width / 24, y: rect.height / 24)
        return base.applying(transform)
    }

    private static func pt(_ posX: CGFloat, _ posY: CGFloat) -> CGPoint {
        CGPoint(x: posX, y: posY)
    }

    private static let agyPath: Path = {
        var path = Path()
        path.move(to: pt(12, 3.45))
        path.addCurve(to: pt(6.50, 12.15), control1: pt(8.75, 3.45), control2: pt(7.45, 7.40))
        path.addCurve(to: pt(2.75, 19.55), control1: pt(5.60, 16.45), control2: pt(4.15, 18.25))
        path.addCurve(to: pt(3.45, 20.55), control1: pt(2.30, 19.98), control2: pt(2.68, 20.55))
        path.addCurve(to: pt(8.55, 15.10), control1: pt(5.60, 20.55), control2: pt(7.20, 17.55))
        path.addCurve(to: pt(12, 12.55), control1: pt(9.60, 13.25), control2: pt(10.65, 12.55))
        path.addCurve(to: pt(15.45, 15.10), control1: pt(13.35, 12.55), control2: pt(14.40, 13.25))
        path.addCurve(to: pt(20.55, 20.55), control1: pt(16.80, 17.55), control2: pt(18.40, 20.55))
        path.addCurve(to: pt(21.25, 19.55), control1: pt(21.32, 20.55), control2: pt(21.70, 19.98))
        path.addCurve(to: pt(17.50, 12.15), control1: pt(19.85, 18.25), control2: pt(18.40, 16.45))
        path.addCurve(to: pt(12, 3.45), control1: pt(16.55, 7.40), control2: pt(15.25, 3.45))
        path.closeSubpath()
        return path
    }()

    private static let codexPath: Path = {
        var path = Path()
        path.move(to: pt(19.43, 10.01))
        path.addCurve(to: pt(17.44, 17.44), control1: pt(21.72, 12.46), control2: pt(20.65, 16.46))
        path.addCurve(to: pt(10.01, 19.43), control1: pt(16.46, 20.65), control2: pt(12.46, 21.72))
        path.addCurve(to: pt(4.57, 13.99), control1: pt(6.74, 20.19), control2: pt(3.81, 17.26))
        path.addCurve(to: pt(6.56, 6.56), control1: pt(2.28, 11.54), control2: pt(3.35, 7.54))
        path.addCurve(to: pt(13.99, 4.57), control1: pt(7.54, 3.35), control2: pt(11.54, 2.28))
        path.addCurve(to: pt(19.43, 10.01), control1: pt(17.26, 3.81), control2: pt(20.19, 6.74))
        path.closeSubpath()
        path.move(to: pt(8.8, 9.6))
        path.addLine(to: pt(10.7, 12))
        path.addLine(to: pt(8.8, 14.4))
        path.move(to: pt(12.8, 14.4))
        path.addLine(to: pt(15.8, 14.4))
        return path
    }()

    private static let claudePath: Path = {
        let coords: [(CGFloat, CGFloat)] = [
            (7.81, 2.60), (8.64, 2.70), (8.93, 2.99), (12.10, 9.81), (12.73, 3.96), (13.02, 3.28),
            (13.46, 2.94), (14.05, 3.09), (14.39, 3.57), (13.46, 9.22), (17.41, 4.79), (18.33, 4.69),
            (18.87, 5.47), (18.67, 6.45), (16.19, 9.66), (15.51, 10.88), (20.67, 10.00), (21.30, 10.34),
            (21.11, 11.17), (15.02, 12.68), (20.43, 13.02), (21.40, 14.00), (21.35, 14.29), (20.23, 14.73),
            (14.92, 13.51), (19.35, 17.80), (19.40, 18.19), (19.16, 18.48), (18.92, 18.43), (14.92, 15.26),
            (17.07, 18.67), (17.02, 19.84), (16.58, 19.99), (15.99, 19.79), (12.97, 15.12), (12.78, 15.51),
            (12.29, 20.96), (11.56, 21.40), (11.03, 21.01), (10.83, 20.28), (11.95, 14.58), (7.96, 19.55),
            (7.37, 19.99), (6.79, 19.74), (6.98, 18.96), (10.83, 13.90), (5.86, 17.11), (4.89, 17.21),
            (4.60, 16.92), (4.79, 16.14), (10.05, 12.97), (10.00, 12.73), (9.52, 12.68), (3.28, 12.44),
            (2.60, 11.85), (2.99, 11.32), (10.10, 11.81), (4.16, 7.47), (4.06, 6.64), (4.40, 6.25),
            (5.38, 6.20), (9.71, 9.52), (10.00, 9.47), (7.13, 4.45), (6.93, 3.53), (7.47, 2.75)
        ]
        var path = Path()
        for (index, coord) in coords.enumerated() {
            let dest = CGPoint(x: coord.0, y: coord.1)
            if index == 0 {
                path.move(to: dest)
            } else {
                path.addLine(to: dest)
            }
        }
        path.closeSubpath()
        return path
    }()
}
