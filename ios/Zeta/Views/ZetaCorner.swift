import SwiftUI

/// 全应用统一的语义圆角档位（pt），配合嵌套同心关系使用。
enum ZetaCorner {
    static let micro: CGFloat = 4
    static let control: CGFloat = 8
    static let nested: CGFloat = 12
    static let card: CGFloat = 16
    static let surface: CGFloat = 20
    static let panel: CGFloat = 24
}

extension Shape where Self == RoundedRectangle {
    /// 连续曲率圆角矩形（显式 `.continuous`，避免误落入固定圆弧）。
    static func zetaRect(_ radius: CGFloat) -> RoundedRectangle {
        RoundedRectangle(cornerRadius: radius, style: .continuous)
    }
}

extension Shape where Self == Capsule {
    /// 连续曲率胶囊形状（显式 `.continuous`）。
    static var zetaCapsule: Capsule {
        Capsule(style: .continuous)
    }
}
