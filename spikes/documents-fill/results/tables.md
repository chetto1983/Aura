
### type

Right / wrong / left empty, % of the arrivals.

| Arm | Threshold chosen on A | B+C, 33 documents x 5 orders | range over the orders, of 33 | chosen on B+C | all 62, each half with the other's threshold |
|---|---|---|---|---|---|
| a. type's name in the text | 0.95 | 79 / 9 / 12 | 26–26 · 3–3 · 4–4 | 0.95 | 81 / 11 / 8 |
| b. MLP (Paperless) | 0.8 | 64 / 3 / 33 | 19–23 · 0–2 · 9–13 | 0.9 | 63 / 3 / 34 |
| b. naive Bayes | 0.95 | 56 / 5 / 39 | 17–22 · 1–3 · 10–15 | 0.9 | 61 / 5 / 34 |
| b. logistic regression | 0.7 | 72 / 4 / 24 | 21–25 · 1–2 · 6–11 | 0.7 | 72 / 3 / 25 |
| b. log. regression, no stemmer | 0.7 | 74 / 4 / 22 | 23–25 · 1–2 · 6–9 | 0.7 | 73 / 3 / 24 |
| c. d1, described list | 0.4 | 82 / 6 / 12 | 27–27 · 2–2 · 4–4 | 0.5 | 84 / 3 / 13 |
| c. d1, names only | 0 | 97 / 3 / 0 | 32–32 · 1–1 · 0–0 | 0.3 | 97 / 2 / 2 |
| d. 3 nearest, vote | 0.95 | 32 / 0 / 68 | 9–12 · 0–0 · 21–24 | 0.95 | 35 / 0 / 65 |
| e. MLP, else d1 | 0.95, 0.4 | 85 / 7 / 8 | 27–29 · 2–3 · 2–3 | 0.9, 0.5 | 87 / 5 / 8 |
| e. log. regression, else d1 | 0.9, 0.4 | 82 / 6 / 12 | 26–29 · 1–3 · 3–4 | 0.95, 0.5 | 85 / 4 / 12 |
| e. naive Bayes, else d1 | 0.95, 0.4 | 83 / 8 / 8 | 26–30 · 1–4 · 2–3 | 0.9, 0.6 | 85 / 7 / 7 |
| e. nearest, else d1 | 0.95, 0.4 | 85 / 6 / 8 | 28–29 · 2–2 · 2–3 | 0.95, 0.5 | 87 / 3 / 9 |
| e. d1, else log. regression | 0.4, 0.4 | 88 / 6 / 5 | 28–30 · 2–2 · 1–3 | 0.6, 0.5 | 92 / 3 / 5 |
| e. name, else d1 | 0.95, 0.95 | 79 / 9 / 12 | 26–26 · 3–3 · 4–4 | 0.95, 0.4 | 81 / 11 / 8 |
| e. log. regression, else d1 names | 0.95, 0 | 95 / 5 / 0 | 31–32 · 1–2 · 0–0 | 0.95, 0.3 | 95 / 3 / 2 |
| e. d1 names, else log. regression | 0, 0.95 | 97 / 3 / 0 | 32–32 · 1–1 · 0–0 | 0.3, 0.6 | 97 / 2 / 1 |
| b. MLP at Paperless's own 0.3 | 0.3 fixed | 82 / 8 / 10 | 25–29 · 2–4 · 2–4 | | 79 / 12 / 9 |

**type, by how many documents were confirmed before** (all 62, five orders)

| Arm | 0–5 | 6–10 | 11–20 | 21–40 | 41–61 |
|---|---|---|---|---|---|
| a. type's name in the text | 83 / 10 / 7 | 80 / 8 / 12 | 78 / 18 / 4 | 81 / 10 / 9 | 81 / 10 / 9 |
| b. MLP (Paperless) | 23 / 23 / 53 | 36 / 0 / 64 | 58 / 4 / 38 | 63 / 0 / 37 | 83 / 0 / 17 |
| b. naive Bayes | 20 / 30 / 50 | 36 / 0 / 64 | 56 / 12 / 32 | 63 / 1 / 36 | 79 / 0 / 21 |
| b. logistic regression | 30 / 27 / 43 | 44 / 0 / 56 | 64 / 4 / 32 | 76 / 0 / 24 | 90 / 0 / 10 |
| b. log. regression, no stemmer | 33 / 27 / 40 | 44 / 0 / 56 | 66 / 4 / 30 | 77 / 0 / 23 | 90 / 0 / 10 |
| c. d1, described list | 97 / 0 / 3 | 88 / 0 / 12 | 86 / 8 / 6 | 79 / 1 / 20 | 83 / 5 / 12 |
| c. d1, names only | 97 / 0 / 3 | 100 / 0 / 0 | 98 / 0 / 2 | 95 / 3 / 2 | 97 / 2 / 1 |
| d. 3 nearest, vote | 7 / 0 / 93 | 16 / 0 / 84 | 22 / 0 / 78 | 37 / 0 / 63 | 51 / 0 / 49 |
| e. MLP, else d1 | 87 / 10 / 3 | 88 / 0 / 12 | 82 / 12 / 6 | 87 / 1 / 12 | 90 / 5 / 6 |
| e. log. regression, else d1 | 80 / 17 / 3 | 88 / 0 / 12 | 88 / 6 / 6 | 81 / 1 / 18 | 88 / 2 / 10 |
| e. naive Bayes, else d1 | 67 / 30 / 3 | 88 / 0 / 12 | 80 / 16 / 4 | 87 / 2 / 11 | 91 / 3 / 6 |
| e. nearest, else d1 | 97 / 0 / 3 | 88 / 0 / 12 | 86 / 8 / 6 | 85 / 1 / 14 | 88 / 5 / 8 |
| e. d1, else log. regression | 97 / 0 / 3 | 92 / 0 / 8 | 88 / 8 / 4 | 93 / 1 / 6 | 92 / 5 / 3 |
| e. name, else d1 | 83 / 10 / 7 | 80 / 8 / 12 | 78 / 18 / 4 | 81 / 10 / 9 | 81 / 10 / 9 |
| e. log. regression, else d1 names | 80 / 17 / 3 | 100 / 0 / 0 | 98 / 0 / 2 | 95 / 3 / 2 | 97 / 2 / 1 |
| e. d1 names, else log. regression | 97 / 0 / 3 | 100 / 0 / 0 | 98 / 0 / 2 | 95 / 3 / 2 | 98 / 2 / 0 |

**type, by how many confirmed documents carried that very label**

| Arm | 0 | 1 | 2 | 3–4 | 5+ |
|---|---|---|---|---|---|
| a. type's name in the text | 78 / 16 / 7 | 75 / 12 / 12 | 67 / 17 / 17 | 64 / 31 / 5 | 93 / 1 / 6 |
| b. MLP (Paperless) | 0 / 18 / 82 | 52 / 2 / 45 | 57 / 0 / 43 | 69 / 0 / 31 | 85 / 0 / 15 |
| b. naive Bayes | 0 / 31 / 69 | 48 / 5 / 48 | 57 / 0 / 43 | 67 / 0 / 33 | 83 / 0 / 17 |
| b. logistic regression | 0 / 22 / 78 | 52 / 0 / 48 | 77 / 0 / 23 | 89 / 0 / 11 | 92 / 0 / 8 |
| b. log. regression, no stemmer | 0 / 22 / 78 | 60 / 0 / 40 | 77 / 0 / 23 | 91 / 0 / 9 | 92 / 0 / 8 |
| c. d1, described list | 93 / 2 / 4 | 92 / 0 / 8 | 83 / 0 / 17 | 80 / 9 / 11 | 80 / 3 / 17 |
| c. d1, names only | 98 / 0 / 2 | 95 / 0 / 5 | 97 / 0 / 3 | 98 / 0 / 2 | 96 / 4 / 0 |
| d. 3 nearest, vote | 0 / 0 / 100 | 12 / 0 / 88 | 33 / 0 / 67 | 33 / 0 / 67 | 54 / 0 / 46 |
| e. MLP, else d1 | 84 / 11 / 4 | 90 / 2 / 8 | 83 / 0 / 17 | 80 / 9 / 11 | 91 / 3 / 6 |
| e. log. regression, else d1 | 82 / 13 / 4 | 92 / 0 / 8 | 83 / 0 / 17 | 82 / 7 / 11 | 85 / 1 / 14 |
| e. naive Bayes, else d1 | 64 / 31 / 4 | 92 / 5 / 2 | 83 / 0 / 17 | 82 / 7 / 11 | 92 / 1 / 6 |
| e. nearest, else d1 | 93 / 2 / 4 | 92 / 0 / 8 | 83 / 0 / 17 | 80 / 9 / 11 | 88 / 3 / 9 |
| e. d1, else log. regression | 93 / 2 / 4 | 92 / 0 / 8 | 87 / 0 / 13 | 91 / 9 / 0 | 94 / 3 / 4 |
| e. name, else d1 | 78 / 16 / 7 | 75 / 12 / 12 | 67 / 17 / 17 | 64 / 31 / 5 | 93 / 1 / 6 |
| e. log. regression, else d1 names | 87 / 11 / 2 | 95 / 0 / 5 | 97 / 0 / 3 | 98 / 0 / 2 | 96 / 4 / 0 |
| e. d1 names, else log. regression | 98 / 0 / 2 | 95 / 0 / 5 | 97 / 0 / 3 | 100 / 0 / 0 | 96 / 4 / 0 |
| arrivals | 45 | 40 | 30 | 55 | 140 |

**type: right / wrong / empty at every threshold** (B+C, five orders, %)

| Arm | 0 | 0.3 | 0.4 | 0.5 | 0.6 | 0.7 | 0.8 | 0.9 | 0.95 |
|---|---|---|---|---|---|---|---|---|---|
| a. type's name in the text | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 | 79 / 9 / 12 |
| b. MLP (Paperless) | 84 / 14 / 2 | 82 / 8 / 10 | 79 / 8 / 13 | 76 / 7 / 17 | 75 / 5 / 19 | 69 / 5 / 26 | 64 / 3 / 33 | 53 / 1 / 47 | 41 / 1 / 59 |
| b. naive Bayes | 80 / 18 / 2 | 80 / 18 / 2 | 79 / 15 / 5 | 78 / 13 / 9 | 76 / 9 / 15 | 71 / 7 / 22 | 69 / 5 / 26 | 65 / 5 / 30 | 56 / 5 / 39 |
| b. logistic regression | 87 / 12 / 2 | 82 / 8 / 10 | 81 / 7 / 12 | 79 / 6 / 15 | 76 / 4 / 20 | 72 / 4 / 24 | 65 / 4 / 32 | 48 / 2 / 50 | 28 / 2 / 70 |
| b. log. regression, no stemmer | 87 / 11 / 2 | 83 / 8 / 9 | 81 / 7 / 12 | 81 / 7 / 13 | 76 / 5 / 19 | 74 / 4 / 22 | 65 / 3 / 32 | 50 / 2 / 48 | 29 / 2 / 68 |
| c. d1, described list | 91 / 9 / 0 | 88 / 6 / 6 | 82 / 6 / 12 | 76 / 0 / 24 | 73 / 0 / 27 | 58 / 0 / 42 | 42 / 0 / 58 | 39 / 0 / 61 | 18 / 0 / 82 |
| c. d1, names only | 97 / 3 / 0 | 94 / 0 / 6 | 88 / 0 / 12 | 88 / 0 / 12 | 85 / 0 / 15 | 85 / 0 / 15 | 85 / 0 / 15 | 73 / 0 / 27 | 55 / 0 / 45 |
| d. 3 nearest, vote | 67 / 31 / 2 | 67 / 31 / 2 | 64 / 31 / 5 | 64 / 31 / 5 | 64 / 26 / 10 | 61 / 19 / 20 | 45 / 13 / 42 | 33 / 5 / 62 | 32 / 0 / 68 |

### sender

Right / wrong / left empty, % of the arrivals.

| Arm | Threshold chosen on A | B+C, 33 documents x 5 orders | range over the orders, of 33 | chosen on B+C | all 62, each half with the other's threshold |
|---|---|---|---|---|---|
| a. known name in the text | 0.95 | 69 / 1 / 30 | 20–25 · 0–1 · 8–13 | 0.95 | 73 / 1 / 27 |
| b. MLP (Paperless) | 0.9 | 40 / 2 / 58 | 11–16 · 0–3 · 17–22 | 0.9 | 46 / 2 / 53 |
| b. naive Bayes | 0.95 | 32 / 5 / 63 | 9–12 · 1–3 · 19–22 | 0.95 | 38 / 4 / 58 |
| b. logistic regression | 0.8 | 34 / 3 / 63 | 10–13 · 0–2 · 19–22 | 0.6 | 45 / 3 / 53 |
| b. log. regression, no stemmer | 0.8 | 34 / 3 / 63 | 10–13 · 0–2 · 19–22 | 0.6 | 45 / 3 / 53 |
| c. d1, all known senders | 0.3 | 67 / 1 / 32 | 20–25 · 0–1 · 8–12 | 0.3 | 70 / 3 / 27 |
| c. d1, senders of the 5 nearest | 0.5 | 39 / 0 / 61 | 11–15 · 0–0 · 18–22 | 0.4 | 47 / 1 / 52 |
| d. 3 nearest, vote | 0.9 | 40 / 0 / 60 | 11–15 · 0–0 · 18–22 | 0.9 | 45 / 0 / 55 |
| rule: first piece of text | 0.95 | 85 / 15 / 0 | 28–28 · 5–5 · 0–0 | 0.95 | 87 / 13 / 0 |
| rule: first firm, owner unknown | 0.95 | 55 / 45 / 0 | 18–18 · 15–15 · 0–0 | 0.95 | 58 / 42 / 0 |
| rule: first firm, owner told | 0.95 | 97 / 3 / 0 | 32–32 · 1–1 · 0–0 | 0.95 | 98 / 2 / 0 |
| d. d1 picks the piece, owner unknown | 0.4 | 76 / 18 / 6 | 25–25 · 6–6 · 2–2 | 0.9 | 55 / 13 / 32 |
| d. d1 picks the piece, owner told | 0.4 | 97 / 0 / 3 | 32–32 · 0–0 · 1–1 | 0.5 | 97 / 0 / 3 |
| e. known name, else d1 piece (told) | 0.95, 0.5 | 96 / 1 / 3 | 31–32 · 0–1 · 1–1 | 0.95, 0.5 | 97 / 1 / 2 |
| e. known name, else rule (told) | 0.95, 0.95 | 96 / 4 / 0 | 31–32 · 1–2 · 0–0 | 0.95, 0.95 | 98 / 2 / 0 |
| e. known name, else d1 known | 0.95, 0.95 | 69 / 1 / 30 | 20–25 · 0–1 · 8–13 | 0.95, 0.95 | 73 / 1 / 27 |
| b. MLP at Paperless's own 0.3 | 0.3 fixed | 59 / 22 / 19 | 16–22 · 4–12 · 4–8 | | 60 / 21 / 19 |

**sender, by how many documents were confirmed before** (all 62, five orders)

| Arm | 0–5 | 6–10 | 11–20 | 21–40 | 41–61 |
|---|---|---|---|---|---|
| a. known name in the text | 23 / 0 / 77 | 48 / 4 / 48 | 64 / 2 / 34 | 73 / 0 / 27 | 96 / 0 / 4 |
| b. MLP (Paperless) | 10 / 13 / 77 | 20 / 4 / 76 | 34 / 0 / 66 | 44 / 0 / 56 | 70 / 0 / 30 |
| b. naive Bayes | 13 / 27 / 60 | 20 / 8 / 72 | 34 / 0 / 66 | 33 / 2 / 65 | 57 / 0 / 43 |
| b. logistic regression | 17 / 27 / 57 | 20 / 4 / 76 | 34 / 0 / 66 | 42 / 0 / 58 | 66 / 0 / 34 |
| b. log. regression, no stemmer | 17 / 27 / 57 | 20 / 4 / 76 | 34 / 0 / 66 | 42 / 0 / 58 | 66 / 0 / 34 |
| c. d1, all known senders | 20 / 17 / 63 | 48 / 8 / 44 | 62 / 2 / 36 | 70 / 1 / 29 | 93 / 0 / 7 |
| c. d1, senders of the 5 nearest | 17 / 3 / 80 | 32 / 4 / 64 | 40 / 2 / 58 | 47 / 1 / 52 | 63 / 0 / 37 |
| d. 3 nearest, vote | 10 / 0 / 90 | 24 / 0 / 76 | 34 / 0 / 66 | 46 / 0 / 54 | 65 / 0 / 35 |
| rule: first piece of text | 97 / 3 / 0 | 92 / 8 / 0 | 94 / 6 / 0 | 79 / 21 / 0 | 88 / 12 / 0 |
| rule: first firm, owner unknown | 63 / 37 / 0 | 60 / 40 / 0 | 54 / 46 / 0 | 54 / 46 / 0 | 62 / 38 / 0 |
| rule: first firm, owner told | 100 / 0 / 0 | 100 / 0 / 0 | 100 / 0 / 0 | 97 / 3 / 0 | 98 / 2 / 0 |
| d. d1 picks the piece, owner unknown | 47 / 13 / 40 | 76 / 4 / 20 | 62 / 14 / 24 | 45 / 18 / 37 | 58 / 10 / 32 |
| d. d1 picks the piece, owner told | 97 / 0 / 3 | 100 / 0 / 0 | 100 / 0 / 0 | 94 / 0 / 6 | 97 / 0 / 3 |
| e. known name, else d1 piece (told) | 97 / 0 / 3 | 96 / 4 / 0 | 98 / 2 / 0 | 97 / 0 / 3 | 98 / 0 / 2 |
| e. known name, else rule (told) | 100 / 0 / 0 | 96 / 4 / 0 | 98 / 2 / 0 | 97 / 3 / 0 | 98 / 2 / 0 |
| e. known name, else d1 known | 23 / 0 / 77 | 48 / 4 / 48 | 64 / 2 / 34 | 73 / 0 / 27 | 96 / 0 / 4 |

**sender, by how many confirmed documents carried that very label**

| Arm | 0 | 1 | 2 | 3–4 | 5+ |
|---|---|---|---|---|---|
| a. known name in the text | 0 / 2 / 98 | 100 / 0 / 0 | 100 / 0 / 0 | 95 / 0 / 5 | 95 / 0 / 5 |
| b. MLP (Paperless) | 0 / 5 / 95 | 41 / 1 / 57 | 65 / 0 / 35 | 67 / 0 / 33 | 88 / 0 / 12 |
| b. naive Bayes | 0 / 15 / 85 | 25 / 0 / 75 | 55 / 0 / 45 | 60 / 0 / 40 | 85 / 0 / 15 |
| b. logistic regression | 0 / 11 / 89 | 33 / 0 / 67 | 67 / 0 / 33 | 70 / 0 / 30 | 85 / 0 / 15 |
| b. log. regression, no stemmer | 0 / 11 / 89 | 35 / 0 / 65 | 67 / 0 / 33 | 68 / 0 / 32 | 85 / 0 / 15 |
| c. d1, all known senders | 0 / 10 / 90 | 95 / 1 / 4 | 100 / 0 / 0 | 90 / 0 / 10 | 92 / 0 / 8 |
| c. d1, senders of the 5 nearest | 0 / 2 / 98 | 61 / 3 / 36 | 71 / 0 / 29 | 58 / 0 / 42 | 65 / 0 / 35 |
| d. 3 nearest, vote | 0 / 0 / 100 | 36 / 0 / 64 | 64 / 0 / 36 | 72 / 0 / 28 | 88 / 0 / 12 |
| rule: first piece of text | 88 / 12 / 0 | 87 / 13 / 0 | 82 / 18 / 0 | 87 / 13 / 0 | 95 / 5 / 0 |
| rule: first firm, owner unknown | 52 / 48 / 0 | 55 / 45 / 0 | 58 / 42 / 0 | 53 / 47 / 0 | 82 / 18 / 0 |
| rule: first firm, owner told | 100 / 0 / 0 | 100 / 0 / 0 | 100 / 0 / 0 | 95 / 5 / 0 | 95 / 5 / 0 |
| d. d1 picks the piece, owner unknown | 52 / 16 / 31 | 56 / 19 / 25 | 64 / 15 / 22 | 53 / 8 / 38 | 48 / 0 / 52 |
| d. d1 picks the piece, owner told | 99 / 0 / 1 | 100 / 0 / 0 | 100 / 0 / 0 | 90 / 0 / 10 | 92 / 0 / 8 |
| e. known name, else d1 piece (told) | 96 / 2 / 1 | 100 / 0 / 0 | 100 / 0 / 0 | 95 / 0 / 5 | 95 / 0 / 5 |
| e. known name, else rule (told) | 98 / 2 / 0 | 100 / 0 / 0 | 100 / 0 / 0 | 95 / 5 / 0 | 95 / 5 / 0 |
| e. known name, else d1 known | 0 / 2 / 98 | 100 / 0 / 0 | 100 / 0 / 0 | 95 / 0 / 5 | 95 / 0 / 5 |
| arrivals | 80 | 75 | 55 | 60 | 40 |

**sender: right / wrong / empty at every threshold** (B+C, five orders, %)

| Arm | 0 | 0.3 | 0.4 | 0.5 | 0.6 | 0.7 | 0.8 | 0.9 | 0.95 |
|---|---|---|---|---|---|---|---|---|---|
| a. known name in the text | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 | 69 / 1 / 30 |
| b. MLP (Paperless) | 61 / 37 / 2 | 59 / 22 / 19 | 56 / 15 / 29 | 53 / 13 / 35 | 50 / 9 / 41 | 47 / 7 / 47 | 44 / 5 / 51 | 40 / 2 / 58 | 33 / 1 / 66 |
| b. naive Bayes | 46 / 52 / 2 | 45 / 43 / 12 | 44 / 33 / 23 | 42 / 25 / 33 | 41 / 18 / 41 | 39 / 15 / 46 | 37 / 12 / 52 | 34 / 8 / 58 | 32 / 5 / 63 |
| b. logistic regression | 62 / 36 / 2 | 59 / 11 / 30 | 53 / 9 / 38 | 50 / 8 / 41 | 47 / 7 / 47 | 41 / 4 / 55 | 34 / 3 / 63 | 28 / 2 / 69 | 15 / 2 / 82 |
| b. log. regression, no stemmer | 61 / 38 / 2 | 59 / 14 / 27 | 53 / 9 / 38 | 50 / 8 / 41 | 47 / 7 / 47 | 41 / 5 / 55 | 34 / 3 / 63 | 30 / 2 / 67 | 16 / 2 / 81 |
| c. d1, all known senders | 69 / 29 / 2 | 67 / 1 / 32 | 53 / 0 / 47 | 44 / 0 / 56 | 36 / 0 / 64 | 18 / 0 / 82 | 8 / 0 / 92 | 5 / 0 / 95 | 0 / 0 / 100 |
| c. d1, senders of the 5 nearest | 68 / 30 / 2 | 61 / 4 / 35 | 53 / 1 / 46 | 39 / 0 / 61 | 27 / 0 / 73 | 15 / 0 / 85 | 7 / 0 / 93 | 3 / 0 / 97 | 0 / 0 / 100 |
| d. 3 nearest, vote | 56 / 42 / 2 | 56 / 42 / 2 | 56 / 39 / 5 | 56 / 39 / 5 | 56 / 35 / 9 | 56 / 26 / 18 | 52 / 6 / 42 | 40 / 0 / 60 | 31 / 0 / 69 |
| rule: first piece of text | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 | 85 / 15 / 0 |
| rule: first firm, owner unknown | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 | 55 / 45 / 0 |
| rule: first firm, owner told | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 | 97 / 3 / 0 |
| d. d1 picks the piece, owner unknown | 79 / 21 / 0 | 79 / 18 / 3 | 76 / 18 / 6 | 73 / 18 / 9 | 73 / 18 / 9 | 73 / 18 / 9 | 55 / 18 / 27 | 33 / 9 / 58 | 0 / 3 / 97 |
| d. d1 picks the piece, owner told | 97 / 3 / 0 | 97 / 0 / 3 | 97 / 0 / 3 | 97 / 0 / 3 | 79 / 0 / 21 | 52 / 0 / 48 | 21 / 0 / 79 | 6 / 0 / 94 | 0 / 0 / 100 |

### date

Right / wrong / left empty, % of the arrivals.

| Arm | Threshold chosen on A | B+C, 33 documents x 5 orders | range over the orders, of 33 | chosen on B+C | all 62, each half with the other's threshold |
|---|---|---|---|---|---|
| a. first date | 0.95 | 76 / 21 / 3 | 25–25 · 7–7 · 1–1 | 0.95 | 73 / 26 / 2 |
| rule: date after its cue word | 0.95 | 67 / 0 / 33 | 22–22 · 0–0 · 11–11 | 0.95 | 65 / 0 / 35 |
| b. d1 among the dates | 0.5 | 52 / 0 / 48 | 17–17 · 0–0 · 16–16 | 0.3 | 58 / 2 / 40 |
| e. cue word, else d1 | 0.95, 0.5 | 76 / 0 / 24 | 25–25 · 0–0 · 8–8 | 0.95, 0.6 | 74 / 0 / 26 |
| e. d1, else cue word | 0.5, 0.95 | 76 / 0 / 24 | 25–25 · 0–0 · 8–8 | 0.6, 0.95 | 74 / 0 / 26 |

**date, by how many documents were confirmed before** (all 62, five orders)

| Arm | 0–5 | 6–10 | 11–20 | 21–40 | 41–61 |
|---|---|---|---|---|---|
| a. first date | 67 / 33 / 0 | 64 / 36 / 0 | 74 / 26 / 0 | 74 / 23 / 3 | 74 / 24 / 2 |
| rule: date after its cue word | 60 / 0 / 40 | 76 / 0 / 24 | 56 / 0 / 44 | 69 / 0 / 31 | 63 / 0 / 37 |
| b. d1 among the dates | 60 / 0 / 40 | 60 / 0 / 40 | 54 / 0 / 46 | 60 / 1 / 39 | 57 / 4 / 39 |
| e. cue word, else d1 | 80 / 0 / 20 | 80 / 0 / 20 | 68 / 0 / 32 | 78 / 0 / 22 | 70 / 0 / 30 |
| e. d1, else cue word | 80 / 0 / 20 | 80 / 0 / 20 | 68 / 0 / 32 | 78 / 0 / 22 | 70 / 0 / 30 |

**date: right / wrong / empty at every threshold** (B+C, five orders, %)

| Arm | 0 | 0.3 | 0.4 | 0.5 | 0.6 | 0.7 | 0.8 | 0.9 | 0.95 |
|---|---|---|---|---|---|---|---|---|---|
| a. first date | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 | 76 / 21 / 3 |
| rule: date after its cue word | 85 / 12 / 3 | 85 / 12 / 3 | 85 / 12 / 3 | 85 / 12 / 3 | 67 / 0 / 33 | 67 / 0 / 33 | 67 / 0 / 33 | 67 / 0 / 33 | 67 / 0 / 33 |
| b. d1 among the dates | 88 / 9 / 3 | 70 / 3 / 27 | 61 / 3 / 36 | 52 / 0 / 48 | 52 / 0 / 48 | 33 / 0 / 67 | 21 / 0 / 79 | 3 / 0 / 97 | 0 / 0 / 100 |

### tags

The tag must have been used on a confirmed document. Counts over B+C, five orders.

| Arm | Threshold chosen on A | tags found | missed | not yet existing | false | documents exactly right, % | per order | all 62: found / missed / false, exactly right % |
|---|---|---|---|---|---|---|---|---|
| never a tag | never | 0 | 54 | 11 | 0 | 61 | 20–20 of 33 | 0 / 115 / 0, 55 |
| a. tag's name in the text | 0.95 | 18 | 36 | 11 | 0 | 72 | 23–24 of 33 | 27 / 88 / 0, 64 |
| b. MLP (Paperless) | 0.95 | 21 | 33 | 11 | 5 | 72 | 22–25 of 33 | 21 / 94 / 5, 61 |
| b. naive Bayes | never | 0 | 54 | 11 | 0 | 61 | 20–20 of 33 | 0 / 115 / 0, 55 |
| b. logistic regression | 0.95 | 13 | 41 | 11 | 3 | 67 | 21–23 of 33 | 36 / 79 / 6, 65 |
| b. log. regression, no stemmer | 0.95 | 15 | 39 | 11 | 3 | 68 | 21–24 of 33 | 39 / 76 / 6, 66 |
| c. d1, described tags | 0.9 | 31 | 23 | 11 | 0 | 79 | 25–27 of 33 | 60 / 55 / 0, 74 |
| c. d1, names only | 0.8 | 31 | 23 | 11 | 0 | 79 | 25–27 of 33 | 65 / 50 / 9, 76 |
| d. 3 nearest, vote | 0.7 | 29 | 25 | 11 | 4 | 76 | 24–26 of 33 | 56 / 59 / 4, 72 |
| e. log. regression or d1 | 0.95 | 23 | 31 | 11 | 3 | 73 | 23–25 of 33 | 52 / 63 / 6, 71 |
| e. nearest or d1 | 0.9 | 41 | 13 | 11 | 3 | 84 | 26–28 of 33 | 70 / 45 / 3, 76 |

**tags at every threshold** (B+C, five orders): found of 54 / false

| Arm | 0.3 | 0.4 | 0.5 | 0.6 | 0.7 | 0.8 | 0.9 | 0.95 |
|---|---|---|---|---|---|---|---|---|
| b. MLP (Paperless) | 39 / 40 | 38 / 19 | 34 / 7 | 31 / 7 | 24 / 7 | 23 / 5 | 23 / 5 | 21 / 5 |
| b. naive Bayes | 38 / 30 | 37 / 16 | 36 / 13 | 34 / 11 | 34 / 7 | 31 / 6 | 30 / 6 | 28 / 6 |
| b. logistic regression | 41 / 17 | 38 / 13 | 37 / 9 | 34 / 8 | 30 / 6 | 26 / 5 | 22 / 4 | 13 / 3 |
| b. log. regression, no stemmer | 42 / 19 | 38 / 12 | 38 / 11 | 34 / 8 | 33 / 6 | 27 / 5 | 23 / 5 | 15 / 3 |
| c. d1, described tags | 49 / 24 | 49 / 11 | 49 / 7 | 49 / 7 | 40 / 7 | 40 / 7 | 31 / 0 | 22 / 0 |
| c. d1, names only | 49 / 38 | 49 / 12 | 40 / 8 | 35 / 0 | 35 / 0 | 31 / 0 | 26 / 0 | 13 / 0 |
| d. 3 nearest, vote | 48 / 32 | 35 / 8 | 30 / 4 | 30 / 4 | 29 / 4 | 23 / 3 | 23 / 3 | 23 / 3 |
| e. log. regression or d1 | 53 / 39 | 53 / 24 | 53 / 16 | 53 / 15 | 42 / 13 | 40 / 12 | 33 / 4 | 23 / 3 |
| e. nearest or d1 | 54 / 50 | 53 / 19 | 53 / 11 | 53 / 11 | 44 / 11 | 43 / 10 | 41 / 3 | 37 / 3 |

**The name proposed for a sender** (62 documents, no threshold)

| Arm | right party | of which exactly the name | spellings proposed, for 15 senders |
|---|---|---|---|
| rule: first piece of text | 54 | 49 | 15 |
| rule: first firm, owner told | 61 | 56 | 17 |
| d. d1 picks the piece, owner told | 61 | 56 | 17 |

**The true type taken off the list** (62 documents): a type is named all the same

| threshold | 0.3 | 0.4 | 0.5 | 0.6 | 0.7 | 0.8 | 0.9 | 0.95 |
|---|---|---|---|---|---|---|---|---|
| described list | 8 | 5 | 4 | 1 | 0 | 0 | 0 | 0 |
| names only | 20 | 9 | 3 | 2 | 0 | 0 | 0 | 0 |

**In the order of their dates** (one order, 62 documents): right / wrong / empty

| Field | Arm | count |
|---|---|---|
| type | a. type's name in the text | 50 / 7 / 5 |
| type | b. MLP (Paperless) | 39 / 1 / 22 |
| type | b. naive Bayes | 37 / 2 / 23 |
| type | b. logistic regression | 44 / 1 / 17 |
| type | b. log. regression, no stemmer | 44 / 1 / 17 |
| type | c. d1, described list | 53 / 2 / 7 |
| type | c. d1, names only | 61 / 1 / 0 |
| type | d. 3 nearest, vote | 21 / 0 / 41 |
| type | e. MLP, else d1 | 55 / 2 / 5 |
| type | e. log. regression, else d1 | 55 / 2 / 5 |
| type | e. naive Bayes, else d1 | 54 / 3 / 5 |
| type | e. nearest, else d1 | 55 / 2 / 5 |
| type | e. d1, else log. regression | 57 / 3 / 2 |
| type | e. name, else d1 | 50 / 7 / 5 |
| type | e. log. regression, else d1 names | 60 / 2 / 0 |
| type | e. d1 names, else log. regression | 61 / 1 / 0 |
| sender | a. known name in the text | 45 / 1 / 16 |
| sender | b. MLP (Paperless) | 28 / 0 / 34 |
| sender | b. naive Bayes | 26 / 3 / 33 |
| sender | b. logistic regression | 25 / 1 / 36 |
| sender | b. log. regression, no stemmer | 25 / 1 / 36 |
| sender | c. d1, all known senders | 42 / 3 / 17 |
| sender | c. d1, senders of the 5 nearest | 26 / 0 / 36 |
| sender | d. 3 nearest, vote | 28 / 0 / 34 |
| sender | rule: first piece of text | 54 / 8 / 0 |
| sender | rule: first firm, owner unknown | 36 / 26 / 0 |
| sender | rule: first firm, owner told | 61 / 1 / 0 |
| sender | d. d1 picks the piece, owner unknown | 52 / 8 / 2 |
| sender | d. d1 picks the piece, owner told | 61 / 0 / 1 |
| sender | e. known name, else d1 piece (told) | 59 / 1 / 2 |
| sender | e. known name, else rule (told) | 60 / 2 / 0 |
| sender | e. known name, else d1 known | 45 / 1 / 16 |
| date | a. first date | 45 / 16 / 1 |
| date | rule: date after its cue word | 40 / 0 / 22 |
| date | b. d1 among the dates | 34 / 0 / 28 |
| date | e. cue word, else d1 | 47 / 0 / 15 |
| date | e. d1, else cue word | 47 / 0 / 15 |

**Whole passes, fixed thresholds** (62 documents, five orders): right / wrong / empty, %

| Pass | type | sender | date | all three right | at least one wrong |
|---|---|---|---|---|---|
| Paperless: MLP at 0.3, first date | 79 / 12 / 9 | 60 / 21 / 19 | 73 / 26 / 2 | 37 | 48 |
| no model: type's name, known name else rule, cue word | 81 / 11 / 8 | 98 / 2 / 0 | 65 / 0 / 35 | 55 | 14 |
| with learning behind: d1 names 0.8 else log. regression 0.7, the rest the same | 93 / 1 / 6 | 98 / 2 / 0 | 76 / 0 / 24 | 70 | 2 |
| recommended: d1 names 0.8, known name on top else rule, cue word else d1 0.5 | 89 / 0 / 11 | 98 / 2 / 0 | 76 / 0 / 24 | 66 | 2 |

| Pass, all three right / at least one wrong | 0–5 | 6–10 | 11–20 | 21–40 | 41–61 |
|---|---|---|---|---|---|
| Paperless | 3 / 83 | 8 / 88 | 20 / 70 | 40 / 38 | 59 / 29 |
| no model | 53 / 10 | 64 / 12 | 46 / 20 | 59 / 13 | 53 / 12 |
| with learning behind | 73 / 3 | 68 / 0 | 66 / 2 | 73 / 3 | 70 / 2 |
| recommended | 73 / 0 | 68 / 0 | 62 / 0 | 68 / 3 | 64 / 2 |

**Type: list and threshold chosen on batch A, with the probe of the missing type counted**

| List | Threshold | A: score | A: right / wrong / empty | A: wrong with the type off the list | B+C: right / wrong / empty | B+C: wrong with the type off the list |
|---|---:|---:|---:|---:|---:|---:|
| described | 0 | -122 | 28 / 1 / 0 | 29 | 30 / 3 / 0 | 33 |
| described | 0.3 | 8 | 28 / 1 / 0 | 3 | 29 / 2 / 2 | 5 |
| described | 0.4 | 16 | 26 / 0 / 3 | 2 | 27 / 2 / 4 | 3 |
| described | 0.5 | 20 | 25 / 0 / 4 | 1 | 25 / 0 / 8 | 3 |
| described | 0.6 | 25 | 25 / 0 / 4 | 0 | 24 / 0 / 9 | 1 |
| described | 0.7 | 21 | 21 / 0 / 8 | 0 | 19 / 0 / 14 | 0 |
| described | 0.8 | 16 | 16 / 0 / 13 | 0 | 14 / 0 / 19 | 0 |
| described | 0.9 | 15 | 15 / 0 / 14 | 0 | 13 / 0 / 20 | 0 |
| described | 0.95 | 8 | 8 / 0 / 21 | 0 | 6 / 0 / 27 | 0 |
| names only | 0 | -116 | 29 / 0 / 0 | 29 | 32 / 1 / 0 | 33 |
| names only | 0.3 | -17 | 28 / 0 / 1 | 9 | 31 / 0 / 2 | 11 |
| names only | 0.4 | 7 | 27 / 0 / 2 | 4 | 29 / 0 / 4 | 5 |
| names only | 0.5 | 22 | 27 / 0 / 2 | 1 | 29 / 0 / 4 | 2 |
| names only | 0.6 | 22 | 27 / 0 / 2 | 1 | 28 / 0 / 5 | 1 |
| names only | 0.7 | 27 | 27 / 0 / 2 | 0 | 28 / 0 / 5 | 0 |
| names only | 0.8 | 27 | 27 / 0 / 2 | 0 | 28 / 0 / 5 | 0 |
| names only | 0.9 | 24 | 24 / 0 / 5 | 0 | 24 / 0 / 9 | 0 |
| names only | 0.95 | 17 | 17 / 0 / 12 | 0 | 18 / 0 / 15 | 0 |

**Single counts** (62 documents, right / wrong / empty)

- type at 0.5: names only 56 / 0 / 6, described 50 / 0 / 12
- type at 0.8: names only 55 / 0 / 7, described 30 / 0 / 32
- type, right only by d1 names at 0.8: 5; only by the name in the text: 0
- the sender is among the pieces offered in 61
- the date is among the dates found in 61
- date: cue word 40 / 0 / 22, d1 at 0.5 34 / 0 / 28, cue word else d1 47 / 0 / 15
- sender where the rule and d1 name the same piece: 57 / 0 / 5
- known name, 310 arrivals: whole text [225, 2, 83], first 8 pieces [225, 0, 85]

Dates left empty by the last arm: polizza capannone.pdf (due 2026-01-15, d1 2027-01-15 at 0.4836); EC_gennaio.pdf (due 2026-01-31, d1 2026-01-31 at 0.0802); documento (3).pdf (due 2026-02-05, d1 2026-02-05 at 0.2243); cedolino_2026-01_tarcisio.pdf (due 2026-02-10, d1 2019-09-02 at 0.15); cedolino_2026-01_ornella.pdf (due 2026-02-10, d1 2019-09-02 at 0.1647); EC_febbraio.pdf (due 2026-02-28, d1 2026-02-28 at 0.0571); cedolino_2026-02_tarcisio.pdf (due 2026-03-10, d1 2019-09-02 at 0.1473); cedolino_2026-02_ornella.pdf (due 2026-03-10, d1 2019-09-02 at 0.1764); aaa.pdf (due 2026-03-19, d1 2026-03-19 at 0.1711); polizza furgone 2026.pdf (due 2026-03-20, d1 2027-03-20 at 0.4874); EC_marzo.pdf (due 2026-03-31, d1 2026-03-31 at 0.1292); busta marzo.pdf (due 2026-04-10, d1 2019-09-02 at 0.1327); Scansione 12.pdf (due 2026-04-30, d1 None at 0); estratto aprile.pdf (due 2026-04-30, d1 2026-04-30 at 0.1318); ddt 311.pdf (due 2026-06-23, d1 2026-06-23 at 0.1701)

**Date by the number of options, d1 with no threshold and at 0.5**

| Options | documents | no threshold | at 0.5 |
|---|---:|---:|---:|
| 2–2 | 20 | 20 / 0 / 0 | 17 / 0 / 3 |
| 3–5 | 37 | 30 / 7 / 0 | 17 / 0 / 20 |
| 6–10 | 0 | 0 / 0 / 0 | 0 / 0 / 0 |
| 11–99 | 4 | 4 / 0 / 0 | 0 / 0 / 4 |

**Wordings, batch A only** (29 documents)

| Question | best named option right | 'none' above it | right / wrong at 0.5 |
|---|---:|---:|---:|
| type | 28 | 9 | 20 / 0 |
| type@forced | 28 | 0 | 27 / 0 |
| type@brief-none | 28 | 1 | 25 / 0 |
| type@short | 28 | 12 | 16 / 0 |
| type@short+forced | 27 | 0 | 27 / 0 |
| type@short+brief-none | 28 | 2 | 25 / 0 |
| date | 22 | 20 | 8 / 0 |
| date@forced | 23 | 0 | 22 / 6 |
| date@brief-none | 22 | 14 | 13 / 2 |
| date@short | 20 | 22 | 4 / 1 |
| date@short+forced | 20 | 0 | 18 / 9 |
| date@short+brief-none | 19 | 9 | 13 / 4 |
| line-told | 29 | 0 | 23 / 0 |
| line-told@forced | 29 | 0 | 24 / 0 |
| line-told@brief-none | 29 | 0 | 28 / 0 |
| line-told@short | 27 | 4 | 23 / 0 |
| line-told@short+forced | 28 | 0 | 25 / 0 |
| line-told@short+brief-none | 28 | 2 | 23 / 0 |
| date-marked | 25 | 12 | 17 / 0 |
| date-marked@forced | 25 | 0 | 25 / 4 |
| date-marked@brief-none | 25 | 10 | 18 / 1 |
| date-marked@short | 19 | 16 | 10 / 1 |
| date-marked@short+forced | 17 | 0 | 17 / 12 |
| date-marked@short+brief-none | 17 | 5 | 14 / 6 |
