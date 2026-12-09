# Part-of-speech models

`de.bin.gz` and `en.bin.gz` are averaged-perceptron part-of-speech models (see `../tagger.go`). They are
derived from the following Universal Dependencies treebanks, which are licensed under
**Creative Commons Attribution-ShareAlike 4.0 International (CC BY-SA 4.0)**
(<https://creativecommons.org/licenses/by-sa/4.0/>):

| Model | Treebank | Source |
|---|---|---|
| `de.bin.gz` | UD German-GSD (Google Stanford Dependencies, German) | <https://github.com/UniversalDependencies/UD_German-GSD> |
| `en.bin.gz` | UD English-EWT (English Web Treebank) | <https://github.com/UniversalDependencies/UD_English-EWT> |

Universal Dependencies: <https://universaldependencies.org/>. See the treebank repositories for the
list of annotators and the licence of the underlying texts. The models contain only learned weights, no
text of the treebanks. As derived data they are shared under the same licence, CC BY-SA 4.0.

The treebanks are not part of this repository. Regenerate the models from the repository root with

    go run ./cmd/train-postag

(UD German-HDT is not used: its text may only be used for academic purposes.)

Accuracy on the test sets (UPOS, multiword tokens such as "zum" or "don't" counted as one token): German
94.8 % (93.9 % without punctuation), English 94.8 % (94.1 % without punctuation).
