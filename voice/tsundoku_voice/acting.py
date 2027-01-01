"""How the text wants direct speech to sound: "flüsterte er" is whispered, "she said softly" is soft. Also
where its statements and clauses end.

Offsets refer to normalised text, in which every double quote is `"`. German and English.
"""

import re
from dataclasses import dataclass

WORDS = 8  # of a speech tag that are looked at
STYLES = ("whisper", "soft", "shout")  # the first one found wins


@dataclass(frozen=True)
class Span:
    start: int  # the words between the quotes
    end: int
    style: str  # whisper, soft or shout
    tag_follows: bool = False  # the speech tag comes right after the quote


def _re(pattern: str) -> re.Pattern:
    return re.compile(rf"\b(?:{pattern})\b", re.IGNORECASE)


# Verbs say by themselves that somebody speaks; adverbs only count next to a verb of speech.
CUES = {
    "de": {
        "verbs": {
            "whisper": _re(r"\w{0,4}(?:flüster|wisper)\w*|hauch(?:te|ten|t|e)|gehaucht"),
            "soft": _re(r"(?:ge)?murmel\w*|(?:zu)?raun(?:te|ten|t|e)|(?:zu)?geraunt"),
            "shout": _re(
                r"rief(?:en|st)?|ruf(?:t|e|en)|(?:zu|aus)?gerufen|(?:auf)?schrie(?:n|st)?|schrei(?:t|e|en|st)?|"
                r"geschrien|geschrieen|(?:ge|an)?brüll\w*|(?:ge)?kreisch\w*"
            ),
        },
        "adverbs": {
            "soft": _re(r"leiser?|sanft|mit (?:gedämpfter|leiser|sanfter) stimme"),
            "shout": _re(r"lauthals|laut(?! (?:der|dem|des|einem|einer|eigen))"),
        },
        "speech": _re(
            r"(?:ge)?sag(?:t|te|ten|e|en)|(?:ge)?antwortet?\w*|(?:ge)?frag(?:t|te|ten|e|en)|meint(?:e|en)?|erwider\w*|"
            r"sprach(?:en)?|spricht|gesprochen|erklärt?\w*|entgegnet?\w*|bat(?:en)?|fügte\w*|fuhr|stieß|"
            r"wiederholt?\w*|versprach|begann|flehte|befahl|warnte|seufzte|stöhnte|knurrte|brummte|zischte|"
            r"stammelte|stotterte|drängte"
        ),
        "negation": _re(r"nicht|kaum|nie|niemals|ohne|kein\w*"),
        "cut": _re(r"und|während|als(?! ob)|weil|obwohl|nachdem|bevor"),
    },
    "en": {
        "verbs": {
            "whisper": _re(r"whisper\w*"),
            "soft": _re(r"murmur\w*|mutter(?:s|ed|ing)?|mumbl\w*"),
            "shout": _re(
                r"shout\w*|yell\w*|scream\w*|shriek\w*|bellow\w*|roar(?:s|ed|ing)?|cried|cries|cry|"
                r"call(?:s|ed|ing)? out"
            ),
        },
        "adverbs": {
            "soft": _re(r"softly|quietly|gently|in a (?:low|soft|quiet) voice|under (?:his|her|my|their) breath"),
            "shout": _re(r"loudly|at the top of (?:his|her|my|their) voice"),
        },
        "speech": _re(
            r"said|says?|asks?|asked|repli(?:es|ed)|answer(?:s|ed)?|tells?|told|spoke|add(?:s|ed)|went on|"
            r"continued|began|repeated|explained|insisted|begged|warned|ordered|sighed|breathed|hissed|gasped|"
            r"stammered|urged|demanded"
        ),
        "negation": _re(r"not|never|without|hardly|barely|no longer|\w+n't"),
        "cut": _re(r"and|while|when|because|before|after|as(?= (?:the|a|he|she|they|it)\b)"),
    },
}

_CLAUSE_END = re.compile(r"[.!?;…]")
# A word of two letters or more, its period, and what closes after it.
_PERIOD = re.compile(r"""(?<![^\W\d_])([^\W\d_]{2,})["')\]]*(?<!\.)\.(?!\.)(["')\]]*)""")
_TITLES = frozenset("Dr Mr Mrs Ms Prof St Mme Mlle Sr Sra Dra Sig Dott Dhr Mevr".split())


# A word before a comma, a semicolon or a dash. Not a decimal, and not after "?" or "!".
_COMMA = re.compile(r"""([^\W_]+)["')\]]*(?:[,;]["')\]]*(?=\s)| [–—](?= ["'(]*[^\W_]))""")
_CONJUNCTIONS = {
    lang: re.compile(rf"""([^\W_]+)["')\]]*(?= (?:{words})\s)""")
    for lang, words in {
        "de": "und|oder|aber|sondern|denn",
        "en": "and|or|but",
        "fr": "et|ou|mais",
        "es": "y|e|o|u|pero",
        "it": "e|o|ma",
        "pt": "e|ou|mas",
        "nl": "en|of|maar",
    }.items()
}


def boundaries(text: str, lang: str) -> list[tuple[int, int, str]]:
    """(start, end, kind) of every word before a break, in the order of the text. The kinds:

    - statement: a sentence ends in a period, or the text without punctuation (a heading); any language
    - comma: a comma, semicolon or dash follows
    - conjunction: "und", "or" and the like follow without a comma
    """
    found = {}
    for m in _PERIOD.finditer(text):
        rest = text[m.end() :]
        after = rest.lstrip()
        follows = rest[:1].isspace() and (after[:1].isupper() or after[:1].isdigit() or after[:1] in ('"', "'"))
        # A quote that closes here ends its sentence, whatever comes next.
        if m.group(1) not in _TITLES and (not after or '"' in m.group(2) or follows):
            found[m.span(1)] = "statement"
    body = text.rstrip(" \t\n\"')]")
    heading = re.search(r"[^\W_]+$", body)
    if heading:
        found[heading.span()] = "statement"
    for kind, pattern in (("comma", _COMMA), ("conjunction", _CONJUNCTIONS.get(lang))):
        for m in pattern.finditer(text) if pattern else ():
            found.setdefault(m.span(1), kind)
    return sorted((start, end, kind) for (start, end), kind in found.items())


def _styles(tag: str, clause: str, cues: dict, lang: str) -> set[str]:
    """The styles a speech tag asks for. `clause` is the whole clause the tag was taken from."""
    spoken = bool(cues["speech"].search(tag)) or any(p.search(tag) for p in cues["verbs"].values())
    if not spoken:
        return set()
    # "Er rief sie an": on the phone.
    phoned = lang == "de" and re.search(r"\ban\b\s*(?:$|[,:])", clause) is not None
    found = set()
    for kind in ("verbs", "adverbs"):
        for style, pattern in cues[kind].items():
            for m in pattern.finditer(tag):
                before = " ".join(tag[: m.start()].split()[-2:])
                if cues["negation"].search(before):
                    continue
                if phoned and re.match(r"(?i)rief|ruf", m.group(0)):
                    continue
                found.add(style)
    return found


def _following(rest: str, quoted: str, cues: dict, lang: str) -> tuple[set[str], bool]:
    """The tag right after a quote: its styles, and whether it runs on into the next quote."""
    body = rest.lstrip()
    comma = body.startswith(",")
    body = body.lstrip(", ")
    if not body:
        return set(), False
    if not comma and not body[0].islower():
        # A new sentence; English also writes '"Run!" Tom shouted.'
        if lang == "de" or quoted.rstrip().endswith("."):
            return set(), False
    end = _CLAUSE_END.search(body)
    clause = body[: end.start()] if end else body
    cut = cues["cut"].search(clause, 1)
    tag = " ".join(clause[: cut.start() if cut else len(clause)].split()[:WORDS])
    return _styles(tag, clause, cues, lang), rest.rstrip().endswith(",")


def _preceding(before: str, cues: dict, lang: str) -> set[str]:
    """A tag that ends in a colon right before the quote."""
    before = before.rstrip()
    if not before.endswith(":"):
        return set()
    clause = _CLAUSE_END.split(before[:-1])[-1]
    return _styles(" ".join(clause.split()[-WORDS:]), clause, cues, lang)


def directions(text: str, lang: str) -> list[Span]:
    cues = CUES.get(lang)
    marks = [i for i, c in enumerate(text) if c == '"']
    # An odd number: a quote goes on beyond this text, and which side is inside is unknown.
    if not cues or len(marks) % 2:
        return []
    spans, carried = [], set()
    pairs = list(zip(marks[::2], marks[1::2]))
    for i, (start, end) in enumerate(pairs):
        previous = pairs[i - 1][1] + 1 if i else 0
        following = pairs[i + 1][0] if i + 1 < len(pairs) else len(text)
        after, runs_on = _following(text[end + 1 : following], text[start + 1 : end], cues, lang)
        found = after | carried | _preceding(text[previous:start], cues, lang)
        carried = after if runs_on and following < len(text) else set()
        style = next((s for s in STYLES if s in found), None)
        if style:
            spans.append(Span(start + 1, end, style, bool(after)))
    return spans
