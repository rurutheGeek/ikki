// Every text of the plugin: [English, Japanese]
const TEXT = {
  workouts: ["Workouts", "ワークアウト"], templates: ["Templates", "テンプレート"], exercises: ["Exercises", "種目"], measurements: ["Measurements", "測定"],
  new_workout: ["New workout", "ワークアウトを記録"], new_template: ["New template", "テンプレートを作成"], new_exercise: ["New exercise", "種目を作成"],
  resume: ["Continue workout", "記録を再開"], start: ["Start", "開始"], repeat: ["Repeat", "もう一度行う"], edit: ["Edit", "編集"], remove: ["Delete", "削除"],
  as_template: ["Save as template", "テンプレートにする"], save: ["Save", "保存"], cancel: ["Cancel", "キャンセル"], discard: ["Discard", "破棄"], more: ["Show more", "もっと見る"],
  deleted: ["Deleted", "削除しました"], none: ["Nothing here yet.", "まだありません。"], not_found: ["Not found.", "見つかりません。"],
  name: ["Name", "名前"], started: ["Start", "開始日時"], ended: ["End", "終了日時"], calories: ["Calories (kcal)", "消費カロリー（kcal）"], comment: ["Notes", "メモ"],
  add_exercise: ["Add exercise", "種目を追加"], add_set: ["Add set", "セットを追加"], up: ["Move up", "上へ"], down: ["Move down", "下へ"],
  superset: ["Superset", "スーパーセット"], single: ["None", "なし"], unit: ["Units", "単位"], metric: ["kg, km", "kg・km"], imperial: ["lb, mi", "lb・マイル"],
  set: ["Set", "セット"], rest: ["Rest (s)", "休憩（秒）"], rpe: ["RPE", "RPE"], note: ["Note", "メモ"], done: ["Done", "完了"],
  weight: ["Weight", "重さ"], reps: ["Reps", "回数"], duration: ["Time", "時間"], distance: ["Distance", "距離"], min: ["min", "分"], sec: ["s", "秒"], hour: ["h", "時間"],
  volume: ["Volume", "総重量"], one_rm: ["1RM", "推定1RM"], pace: ["Speed", "速さ"], time: ["Time", "時間"], records: ["Records", "自己ベスト"], history: ["History", "履歴"], sets: ["sets", "セット"], times: ["times", "回"],
  normal: ["Normal", "通常"], warm_up: ["Warm-up", "ウォームアップ"], drop: ["Drop", "ドロップ"], failure: ["Failure", "限界"],
  search: ["Search", "検索"], all: ["All", "すべて"], done_only: ["Performed", "実施済み"], kind: ["Kind", "種類"], muscles: ["Muscles", "筋肉"], equipment: ["Equipment", "器具"], instructions: ["Instructions", "手順"],
  reps_and_weight: ["Weight and reps", "重さと回数"], reps_and_duration: ["Reps and time", "回数と時間"], distance_and_duration: ["Distance and time", "距離と時間"], reps_and_duration_and_distance: ["Reps, time and distance", "回数・時間・距離"],
  date: ["Date", "日時"], value: ["Value", "値"], item: ["Item", "項目"], add_item: ["Add item", "項目を追加"], new_measurement: ["New measurement", "測定を記録"],
  body_weight: ["Weight", "体重"], reviews: ["Reviews", "レビュー"], sugar_level: ["Blood sugar", "血糖値"], body_fat: ["Body fat", "体脂肪率"], need_exercise: ["Add an exercise with a set.", "種目とセットを追加してください。"], need_value: ["Enter a value.", "値を入力してください。"], need_time: ["The end is before the start.", "終了日時が開始日時より前です。"],
  abdominals: ["Abdominals", "腹筋"], abductors: ["Abductors", "外転筋"], adductors: ["Adductors", "内転筋"], biceps: ["Biceps", "上腕二頭筋"], calves: ["Calves", "ふくらはぎ"], chest: ["Chest", "胸"], forearms: ["Forearms", "前腕"],
  glutes: ["Glutes", "臀部"], hamstrings: ["Hamstrings", "ハムストリング"], lats: ["Lats", "広背筋"], lower_back: ["Lower back", "腰"], middle_back: ["Middle back", "背中中部"], neck: ["Neck", "首"], quadriceps: ["Quadriceps", "大腿四頭筋"],
  shoulders: ["Shoulders", "肩"], traps: ["Traps", "僧帽筋"], triceps: ["Triceps", "上腕三頭筋"],
  bands: ["Bands", "バンド"], barbell: ["Barbell", "バーベル"], body_only: ["Body only", "自重"], cable: ["Cable", "ケーブル"], dumbbell: ["Dumbbell", "ダンベル"], e_z_curl_bar: ["E-Z curl bar", "EZバー"], exercise_ball: ["Exercise ball", "バランスボール"],
  foam_roll: ["Foam roll", "フォームローラー"], kettlebells: ["Kettlebells", "ケトルベル"], machine: ["Machine", "マシン"], medicine_ball: ["Medicine ball", "メディシンボール"], other: ["Other", "その他"],
};

export const has = (key) => Object.hasOwn(TEXT, key);
export const texts = (ikki) => (key) => has(key) ? ikki.t({ en: TEXT[key][0], ja: TEXT[key][1] }) : String(key);
