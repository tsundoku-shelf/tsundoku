"""Writes out what Pocket TTS reads as gibberish: digits, ALL CAPS, Roman numerals and a few abbreviations.

Every replacement that fails leaves its match as it was. All patterns are linear in the length of the text.
"""

import re

LANGS = ("de", "en", "fr", "es", "it", "pt", "nl")


def _words(*per_lang: str) -> dict:
    return dict(zip(LANGS, per_lang))


PERCENT = _words("Prozent", "percent", "pour cent", "por ciento", "per cento", "por cento", "procent")
AND = _words("und", "and", "et", "y", "e", "e", "en")
TO = _words("bis", "to", "à", "a", "a", "a", "tot")
COMMA = _words("Komma", "point", "virgule", "coma", "virgola", "vírgula", "komma")
POINT = _words("Punkt", "point", "point", "punto", "punto", "ponto", "punt")
MINUS = _words("minus", "minus", "moins", "menos", "meno", "menos", "min")
DEGREES = _words(
    "Grad Celsius", "degrees Celsius", "degrés Celsius", "grados Celsius", "gradi Celsius", "graus Celsius",
    "graden Celsius",
)
# Currency sign -> (one, several)
CURRENCY = {
    "€": _words(("Euro", "Euro"), ("euro", "euros"), ("euro", "euros"), ("euro", "euros"), ("euro", "euro"),
                ("euro", "euros"), ("euro", "euro")),
    "$": _words(("Dollar", "Dollar"), ("dollar", "dollars"), ("dollar", "dollars"), ("dólar", "dólares"),
                ("dollaro", "dollari"), ("dólar", "dólares"), ("dollar", "dollar")),
}

CHAPTER = (
    "Kapitel|Teil|Buch|Band|Akt|Chapter|Part|Book|Volume|Act|Chapitre|Partie|Livre|Tome|Acte|Capítulo|Parte|Libro|"
    "Acto|Capitolo|Atto|Livro|Ato|Hoofdstuk|Deel|Boek"
)
ROMAN = r"(?=[IVXLC])(?:XC|XL|L?X{0,3})(?:IX|IV|V?I{0,3})"

MONTHS = frozenset("Januar Jänner Februar März April Mai Juni Juli August September Oktober November Dezember".split())
NEUTER = frozenset("Kapitel Kapitels Buch Buches Jahrhundert Jahrhunderts Mal Stockwerk Jahr Jahres".split())
MASCULINE = frozenset(
    "Teil Teils Band Bandes Akt Aktes Tag Tages Stock Weltkrieg Weltkriegs Weltkrieges Geburtstag Geburtstags "
    "Versuch Platz Abschnitt Gesang Brief".split()
)
FEMININE = frozenset("Klasse Etage Reihe Auflage Ausgabe Stunde Woche Nacht Szene Folge Staffel".split())
NOUNS = MONTHS | NEUTER | MASCULINE | FEMININE
# Before "1": "eine" instead of "ein".
ONE_FEMININE = frozenset("Stunde Minute Sekunde Woche Million Milliarde Meile Tasse Seite Nacht Frau".split())
# A capitalised word after "1" that is no noun.
NOT_NOUNS = frozenset("Der Die Das Ein Eine Er Sie Es Ich Wir Und Aber Dann Doch Als In Im Am".split())
DATIVE = frozenset(
    "am im vom zum zur beim dem den des einem einen diesem diesen jedem jeden seinem seinen ihrem ihren".split()
)
PREPOSITIONS = frozenset("in an auf bei mit von nach aus vor seit zu unter über".split())

# No year when one of these follows.
UNITS = frozenset(
    "km m cm mm kg g mg t l ml h ha kWh MW Meter Metern Kilometer Kilometern Euro Dollar Mark Franken Pfund Prozent "
    "Jahre Jahren Mal Stück Menschen Mann Personen Seiten Stunden Minuten Sekunden Tage Tagen Meilen Fuß Tonnen "
    "years meters metres miles kilometers feet foot dollars euros pounds people men pages hours minutes days "
    "percent times".split()
)
SCALES = r"Millionen|Million|Milliarden|Milliarde|millions|million|billions|billion|trillion"


def _safe(replace):
    def wrapped(m):
        try:
            return replace(m)
        except Exception:
            return m.group(0)

    return wrapped


def _sub(pattern: str, replace, text: str) -> str:
    return re.sub(pattern, _safe(replace), text)


def _n(value, lang: str, to: str = "cardinal") -> str:
    from num2words import num2words

    return num2words(value, lang=lang, to=to)


def _before(text: str, pos: int) -> list[str]:
    """The last words before `pos`."""
    return text[max(0, pos - 40) : pos].split()[-2:]


# Abbreviations (German)


def _abbreviations(text: str) -> str:
    def expand(words: str, sentence_too: bool = False):
        def replace(m):
            rest = m.string[m.end() :]
            ends = not rest.strip(" \"')]")
            if sentence_too:
                ends = ends or re.match(r" (?:Der|Die|Das|Er|Sie|Es|Ich|Wir|Dann|Aber|Und) ", rest) is not None
            out = words[0].upper() + words[1:] if m.group(0)[0].isupper() else words
            return out + ("." if ends else "")

        return replace

    for pattern, words in (
        (r"[zZ]\. ?B\.", "zum Beispiel"),
        (r"[dD]\. ?h\.", "das heißt"),
        (r"[uU]\. ?a\.", "unter anderem"),
        (r"[bB]zw\.", "beziehungsweise"),
        (r"Nr\.", "Nummer"),
        (r"[cC]a\.", "circa"),
        (r"[eE]vtl\.", "eventuell"),
        (r"Str\.", "Straße"),
    ):
        text = _sub(r"(?<!\w)" + pattern, expand(words), text)
    text = _sub(r"(?<!\w)usw\.", expand("und so weiter", True), text)
    text = _sub(r"(?<=[a-zäöüß])str\.", expand("straße"), text)
    return _sub(r"(?<!\w)S\.(?= ?\d)", lambda m: "Seite " if m.string[m.end()] != " " else "Seite", text)


# Roman numerals


def _roman_value(numeral: str) -> int:
    values = [{"I": 1, "V": 5, "X": 10, "L": 50, "C": 100}[c] for c in numeral]
    return sum(-v if v < after else v for v, after in zip(values, values[1:] + [0]))


def _roman(text: str, lang: str) -> str:
    whole = re.fullmatch(rf"\s*({ROMAN})\.?\s*", text)
    if whole:
        try:
            word = _n(_roman_value(whole.group(1)), lang)
            return word[0].upper() + word[1:] + ("." if text.rstrip().endswith(".") else "")
        except Exception:
            return text

    def replace(m):
        # "the Part I liked": the pronoun.
        if lang == "en" and m.group(2) == "I" and not re.match(r"$|\s*[.,:;!?)\-–—]", m.string[m.end() :]):
            return m.group(0)
        return m.group(1) + _n(_roman_value(m.group(2)), lang)

    return _sub(rf"(?<!\w)((?i:{CHAPTER}) +)({ROMAN})(?![\w'])", replace, text)


# ALL CAPS


def _is_caps(word: str) -> bool:
    plain = word.replace("ß", "")  # "ÄUßERE": often left small
    return plain == plain.upper() and plain != plain.lower()


def _capitalise(word: str) -> str:
    if len(word) > 1 and re.fullmatch(ROMAN, word):
        return word
    return "-".join(part.capitalize() for part in word.split("-"))


def _caps(text: str) -> str:
    """Runs of ALL CAPS words with at least one real word among them; lone short acronyms stay."""
    words = list(re.finditer(r"[^\W\d_]+(?:['\-][^\W\d_]+)*", text))
    out, done, run = [], 0, []
    for m in [*words, None]:
        if m and _is_caps(m.group(0)):
            run.append(m)
            continue
        if any(len(w.group(0)) >= 4 and re.search("[AEIOUYÄÖÜÀÂÁÉÈÊËÍÌÎÏÓÒÔÚÙÛÅÆØŒ]", w.group(0)) for w in run):
            for w in run:
                out += [text[done : w.start()], _capitalise(w.group(0))]
                done = w.end()
        run = []
    return "".join(out) + text[done:]


# Numbers


def _digits(digits: str, lang: str) -> str:
    return " ".join(_n(int(d), lang) for d in digits)


def _integer(digits: str, lang: str) -> str:
    if len(digits) > 12 or (len(digits) > 1 and digits[0] == "0"):
        return _digits(digits, lang)
    return _n(int(digits), lang)


def _parse(number: str, lang: str) -> tuple[str, str] | None:
    """(digits, decimals) of a number written the way of the language, else None."""
    if lang == "en":
        thousands, comma = ",", r"\."
    else:
        thousands, comma = {"de": r"[.']", "fr": r"[ .]"}.get(lang, r"\."), ","
    m = re.fullmatch(rf"(\d{{1,3}}(?:{thousands}\d{{3}})+|\d+)(?:{comma}(\d+))?", number)
    if not m or (m.group(1)[0] == "0" and not m.group(1).isdigit()):
        return None
    return re.sub(r"\D", "", m.group(1)), m.group(2) or ""


def _value(number: str, lang: str) -> str:
    parsed = _parse(number, lang)
    if parsed is None:  # "1.2.3", "3.5" in German: group by group
        parts = re.split(r"([.,' ])", number)
        words = [
            _integer(p, lang) if i % 2 == 0 else {".": f" {POINT[lang]} ", ",": ", "}.get(p, " ")
            for i, p in enumerate(parts)
        ]
        return "".join(words)
    digits, decimals = parsed
    words = _integer(digits, lang)
    if decimals:
        words += f" {COMMA[lang]} {_digits(decimals, lang)}"
    return words


def _amount(number: str, sign: str, scale: str, lang: str) -> str:
    one, several = CURRENCY[sign][lang]
    digits, decimals = _parse(number, lang) or (None, "")
    cents = ""
    if not scale and len(decimals) == 2:
        number = digits
        cents = "" if decimals == "00" else " " + _n(int(decimals), lang)
    single = not scale and _parse(number, lang) == ("1", "")
    words = _scaled(number, scale, lang)
    if single and lang == "de":
        words = "ein"
    return f"{words} {one if single else several}{cents}"


def _scaled(number: str, scale: str, lang: str) -> str:
    if not scale:
        return _value(number, lang)
    if number == "1" and lang == "de":
        return f"eine {scale}"
    return f"{_value(number, lang)} {scale}"


def _number(m, lang: str) -> str:
    pre, number, letters, scale, sym = (m.group(g) or "" for g in ("pre", "num", "letters", "scale", "sym"))
    pre, sym, scale = pre.strip(), sym.strip(), scale.strip()
    if letters:
        if pre or scale or sym:
            return m.group(0)
        return _suffixed(number, letters, lang) or m.group(0)
    if sym in CURRENCY or pre:
        words = _amount(number, pre or sym, scale, lang)
        return words + (f" {sym}" if pre and sym else "")
    if sym:
        return f"{_scaled(number, scale, lang)} {PERCENT[lang] if sym == '%' else DEGREES[lang]}"
    if scale:
        return _scaled(number, scale, lang)

    rest = m.string[m.end() : m.end() + 20]
    following = re.match(r" ?([^\W\d_]+)", rest)
    following = following.group(1) if following else ""
    if (
        lang in ("de", "en")
        and len(number) == 4
        and number.isdigit()
        and 1100 <= int(number) <= 1999
        and following not in UNITS
        and not re.match(r" ?[%€$°]", rest)
    ):
        return _n(int(number), lang, "year")
    if lang == "de" and number == "1" and following[:1].isupper() and following not in NOT_NOUNS:
        before = _before(m.string, m.start())
        if not (before and re.fullmatch(rf"(?i:{CHAPTER}|Nummer|Seite)", before[-1])):
            return "eine" if following in ONE_FEMININE else "ein"
    return _value(number, lang)


def _suffixed(number: str, letters: str, lang: str) -> str | None:
    """"3rd", "1er", "1980s", "80er"; anything else glued to letters stays."""
    if not number.isdigit() or len(number) > 4:
        return None
    n = int(number)
    decade = n % 10 == 0 and n >= 10
    year = len(number) == 4 and 1100 <= n <= 1999
    if lang == "de" and letters == "er" and decade:
        return _n(n, lang, "year" if year else "cardinal") + "er"
    if lang == "en":
        if letters in ("st", "nd", "rd", "th"):
            return _n(n, lang, "ordinal")
        if letters == "s" and decade:
            words = _n(n, lang, "year" if len(number) == 4 else "cardinal")
            return words[:-1] + "ies" if words.endswith("y") else words + "s"
    if lang == "fr":
        if letters == "er" and n == 1:
            return "premier"
        if letters == "re" and n == 1:
            return "première"
        if letters in ("e", "ème") and n > 1:
            return _n(n, lang, "ordinal")
    return None


def _ordinals(text: str) -> str:
    """German "3." before a month, a known noun or a word in lower case, or at the start of the text."""

    def replace(m):
        noun = m.group(2)
        first = not m.string[: m.start()].strip(" \"'(") and noun not in NOT_NOUNS  # not "12. Der Abschied"
        if not (noun in NOUNS or noun[0].islower() or first):
            return m.group(0)
        word = _n(int(m.group(1)), "de", "ordinal")
        before = [w.lower().strip("\"'(,") for w in _before(m.string, m.start())]
        previous = before[-1] if before else ""
        if previous in DATIVE or (previous == "der" and len(before) == 2 and before[0] in PREPOSITIONS):
            return word + "n"
        if noun in MONTHS:
            return word + ("n" if previous in ("bis", "seit", "ab") else "")
        if previous in ("der", "die", "das", "eine"):
            return word
        if noun in NEUTER or (noun[0].islower() and noun.endswith("es")):
            return word + "s"
        if noun in MASCULINE or (noun[0].islower() and noun.endswith("er")):
            return word + "r"
        return word

    return _sub(r"(?<![\w.,])(\d{1,3})\.(?= +([^\W\d_]+))", replace, text)


def _dates(text: str) -> str:
    """German "3.5.1984"."""

    def replace(m):
        day, month, year = (int(g) for g in m.groups())
        if not (1 <= day <= 31 and 1 <= month <= 12):
            return m.group(0)
        before = _before(m.string, m.start())
        end = "n" if before and before[-1].lower() in DATIVE | {"bis", "seit", "ab"} else ""
        words = [_n(day, "de", "ordinal") + end, _n(month, "de", "ordinal") + end]
        return " ".join([*words, _n(year, "de", "year")])

    return _sub(r"(?<![\w.,])(\d{1,2})\.(\d{1,2})\.(\d{4})(?!\w)", replace, text)


def _times(text: str, lang: str) -> str:
    def replace(m):
        hour, minute = int(m.group(1)), int(m.group(2))
        if lang == "de":
            words = ("ein" if hour == 1 else _n(hour, lang)) + " Uhr"
            return words + (f" {_n(minute, lang)}" if minute else "")
        words = _n(hour, lang)
        if minute:
            oh = "oh " if lang == "en" and minute < 10 else ""
            words += f" {oh}{_n(minute, lang)}"
        return words + (m.group(3) or "")

    return _sub(r"(?<![\w:.,])([01]?\d|2[0-3]):([0-5]\d)(?![\w:])( Uhr\b)?", replace, text)


def _numbers(text: str, lang: str) -> str:
    if lang == "de":
        text = _dates(text)
    text = _times(text, lang)
    # "1914–1918", "3-5", but not chains such as "2024-05-03" or phone numbers.
    text = _sub(
        r"(?<![\w.,\-–])([1-9]\d*(?:[.,]\d+)*|0)(?:-| ?– ?)(?=\d+(?:[.,]\d+)*(?![\w\-–]))",
        lambda m: f"{m.group(1)} {TO[lang]} ",
        text,
    )
    text = _sub(r"(?<![^\s(])[-−](?=\d)", lambda m: f"{MINUS[lang]} ", text)
    if lang == "de":
        text = _ordinals(text)
    group = r"\d{1,3}(?: \d{3})+(?!\d)|" if lang == "fr" else ""
    apostrophe = "'" if lang == "de" else ""
    return _sub(
        rf"(?<![^\W_])(?<!\d[.,])(?P<pre>[€$] ?)?(?P<num>(?:{group}\d+)(?:[.,{apostrophe}]\d+)*)"
        rf"(?P<letters>[^\W\d_]*)(?P<scale> (?:{SCALES})\b)?(?P<sym> ?(?:%|€|\$|°C(?!\w)))?",
        lambda m: _number(m, lang),
        text,
    )


def spell(text: str, lang: str) -> str:
    if lang not in LANGS:
        return text
    out = _abbreviations(text) if lang == "de" else text
    # A dash typed as a hyphen, not between two numbers: Pocket and the rules of pauses know it as a dash.
    out = _sub(r"(?<=[^\s\d]) - (?=\S)|(?<=\d) - (?=[^\s\d])", lambda m: " – ", out)
    out = _caps(_roman(out, lang))
    out = _sub(r"(?<= )&(?= )", lambda m: AND[lang], out)
    out = _numbers(out, lang)
    first = text.lstrip(" \"'(")[:1]
    if first and (first.isdigit() or first in "$€&%-−"):
        out = re.sub(r"[^\W\d_]", lambda m: m.group(0).upper(), out, count=1)
    return out
