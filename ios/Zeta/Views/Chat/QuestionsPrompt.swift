import SwiftUI

/// 一个问题的作答：选中的选项、自己写的（「其他」）和备注（同桌面版 questionAnswer）。
struct QuestionAnswer {
    var chosen: Set<String> = []
    var otherOn = false
    var other = ""
    var notes = ""

    /// 交回去的回答：多选按选项的顺序用 ", " 连起来，自己写的排在最后。
    func text(_ question: Question) -> String {
        var parts = question.options.map(\.label).filter {
            chosen.contains($0) && (question.multiSelect == true || !otherOn)
        }
        let own = other.trimmingCharacters(in: .whitespacesAndNewlines)
        if otherOn, !own.isEmpty { parts.append(own) }
        return parts.joined(separator: ", ")
    }
}

/// AskUserQuestion：多题时单题聚焦配顶部步骤切换，每题选一个或几个，也可以自己写（其他）；带预览的单选题显示选中那项的预览、能写备注；
/// 支持讨论时可先不答，回到对话聊。
struct QuestionsPrompt: View {
    let questions: [Question]
    let noClarify: Bool
    let answer: ([String: any Sendable]) -> Void
    @State private var answers: [String: QuestionAnswer] = [:]
    @State private var activeIndex = 0

    private var safeIndex: Int {
        min(max(activeIndex, 0), max(questions.count - 1, 0))
    }

    private var complete: Bool {
        questions.allSatisfy { isAnswered($0) }
    }

    private var activeQuestion: Question {
        questions[safeIndex]
    }

    private var showNext: Bool {
        questions.count > 1 && !complete && safeIndex < questions.count - 1
    }

    var body: some View {
        if questions.count > 1 {
            QuestionStepBar(
                questions: questions,
                activeIndex: safeIndex,
                isAnswered: { isAnswered(questions[$0]) },
                onSelect: { activeIndex = $0 }
            )
        }
        ScrollView {
            QuestionView(question: activeQuestion, answer: binding(activeQuestion))
        }
        .frame(maxHeight: 380)
        HStack {
            if !noClarify {
                Button("先讨论") { submit("clarify") }
                    .buttonStyle(.glass)
            }
            Button("跳过") { answer(["kind": "deny"]) }
                .buttonStyle(.glass)
            Spacer()
            if showNext {
                Button("下一题") { advanceStep() }
                    .buttonStyle(.glassProminent)
                    .disabled(!isAnswered(activeQuestion))
            } else {
                Button("确定") { submit("answer") }
                    .buttonStyle(.glassProminent)
                    .disabled(!complete)
            }
        }
    }

    private func isAnswered(_ question: Question) -> Bool {
        !(answers[question.question] ?? QuestionAnswer()).text(question).isEmpty
    }

    private func advanceStep() {
        let next = ((safeIndex + 1)..<questions.count).first { !isAnswered(questions[$0]) }
            ?? min(safeIndex + 1, questions.count - 1)
        activeIndex = next
    }

    private func binding(_ question: Question) -> Binding<QuestionAnswer> {
        Binding(
            get: { answers[question.question] ?? QuestionAnswer() },
            set: { answers[question.question] = $0 })
    }

    private func submit(_ kind: String) {
        var texts: [String: String] = [:]
        var notes: [String: String] = [:]
        for question in questions {
            let given = answers[question.question] ?? QuestionAnswer()
            let text = given.text(question)
            if !text.isEmpty { texts[question.question] = text }
            let note = given.notes.trimmingCharacters(in: .whitespacesAndNewlines)
            if !note.isEmpty { notes[question.question] = note }
        }
        answer(["kind": kind, "answers": texts, "notes": notes])
    }
}

private struct QuestionStepBar: View {
    let questions: [Question]
    let activeIndex: Int
    let isAnswered: (Int) -> Bool
    let onSelect: (Int) -> Void

    var body: some View {
        HStack(spacing: 8) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    ForEach(Array(questions.enumerated()), id: \.offset) { index, question in
                        let selected = index == activeIndex
                        let done = isAnswered(index)
                        let label = question.header.nonEmpty ?? String(localized: "第 \(index + 1) 题")
                        Button { onSelect(index) } label: {
                            HStack(spacing: 4) {
                                if done {
                                    Image(systemName: "checkmark")
                                        .font(.caption2.weight(.semibold))
                                        .foregroundStyle(Color.accentColor)
                                }
                                Text(label)
                                    .font(.caption.weight(selected ? .semibold : .regular))
                                    .foregroundStyle(selected || done ? .primary : .secondary)
                            }
                            .padding(.horizontal, 10)
                            .padding(.vertical, 5)
                            .background(
                                selected ? Color(.secondarySystemBackground) : Color(.tertiarySystemFill),
                                in: .zetaCapsule
                            )
                            .overlay(
                                Capsule.zetaCapsule.strokeBorder(
                                    selected ? Color.primary.opacity(0.18) : .clear,
                                    lineWidth: 1
                                )
                            )
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            Text("\(activeIndex + 1) / \(questions.count)")
                .font(.caption.monospacedDigit())
                .foregroundStyle(.secondary)
        }
    }
}

private struct QuestionView: View {
    let question: Question
    @Binding var answer: QuestionAnswer

    private var multi: Bool { question.multiSelect == true }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(question.question).font(.headline)
            if multi {
                Text("可多选")
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.fill.tertiary, in: .zetaRect(ZetaCorner.micro))
            }
            ForEach(question.options, id: \.label) { option in
                ChoiceRow(
                    picked: answer.chosen.contains(option.label) && (multi || !answer.otherOn),
                    multi: multi,
                    label: option.displayTitle,
                    detail: option.displayDetail,
                    badge: option.recommended == true ? String(localized: "推荐") : nil
                ) { pick(option.label) }
            }
            ChoiceRow(
                picked: answer.otherOn,
                multi: multi,
                label: String(localized: "其他"),
                detail: answer.otherOn ? "" : String(localized: "自定义输入")
            ) {
                answer.otherOn.toggle()
                if answer.otherOn, !multi { answer.chosen = [] }
            }
            if answer.otherOn {
                TextField("自定义输入", text: $answer.other, axis: .vertical)
                    .lineLimit(1...4)
                    .textFieldStyle(.roundedBorder)
            }
            if let preview {
                DetailBlock(text: preview)
            }
            if question.takesNotes == true, !answer.chosen.isEmpty {
                TextField("备注（可选）", text: $answer.notes, axis: .vertical)
                    .lineLimit(1...3)
                    .textFieldStyle(.roundedBorder)
            }
        }
    }

    private var preview: String? {
        guard !answer.otherOn else { return nil }
        return question.options.first { answer.chosen.contains($0.label) }?.preview
    }

    private func pick(_ label: String) {
        if multi {
            if answer.chosen.contains(label) { answer.chosen.remove(label) } else { answer.chosen.insert(label) }
        } else {
            answer.chosen = [label]
            answer.otherOn = false
        }
    }
}
