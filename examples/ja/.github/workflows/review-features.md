---
# livw: enabled
# ロードマップに明らかに沿う要望は、週次レビューを待たずに採用する。
name: 機能要望
description: 機能要望が採否待ちになったら、エージェントが検討し、採用することがある
on:
  issues:
    types: [labeled]
    names: [needs-decision]
if: contains(github.event.issue.labels.*.name, 'feature')
permissions:
  contents: read
  issues: read
tools:
  github:
    toolsets: [issues]
safe-outputs:
  github-app:
    client-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_PRIVATE_KEY }}
  # 判断の根拠をレビュアーに残す。
  add-comment:
  # 明らかに沿うものは採用し、着手待ちに進める。
  add-labels:
    allowed: [accepted]
---

# 機能要望を検討する

issue #${{ github.event.issue.number }} と `docs/roadmap.md` のロードマップを読む。

- ロードマップの目標に明らかに沿うなら、`accepted` ラベルを付ける。
- どちらの場合も、沿う目標か、週次レビューに回す理由をコメントする。
