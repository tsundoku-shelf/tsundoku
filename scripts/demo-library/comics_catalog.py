"""Comic and manga volumes of the demo library, built from Wikimedia Commons scans (public domain).

library -> [(series, year, writer, language, rtl, [(number, title, [Commons file names])])]
"""
LIBRARIES = {
    "comics": [
        ("Little Nemo in Slumberland", 1905, "Winsor McCay", "en", False, [
            (1, "Sunday Pages 1905", ["Little_Nemo_1905-11-26_middle_five_panels.jpg", "Little_Nemo_1905-12-17_panel_nine.jpg"]),
            (2, "Sunday Pages 1906", ["Little_Nemo_1906-10-14.jpg", "Little_Nemo_1906-02-11_last_panel.jpg"]),
            (3, "Sunday Pages 1907", ["Little_Nemo_1907-09-29.jpg", "Little_Nemo_1907-12-01_panels_3_and_4.jpg"]),
        ]),
        ("Dream of the Rarebit Fiend", 1904, "Winsor McCay", "en", False, [
            (1, "Dreams of 1905", ["Dreams_of_the_Rarebit_Fiend_(Stokes_1905)_cover.jpg", "Dream_of_the_Rarebit_Fiend_1905-01-07detail.jpg"]),
            (2, "Early Dreams 1905", ["Dream_of_the_Rarebit_Fiend_1905-01-28.jpg", "Dream_of_the_Rarebit_Fiend_1905-02-25_detail.jpg"]),
        ]),
        ("The Yellow Kid", 1896, "Richard F. Outcault", "en", False, [
            (1, "Hogan's Alley", ["Yellow_kid001.gif", "1896-11-15_Yellow_Kid.jpg"]),
            (2, "At the Circus in Hogan's Alley", ["At_the_Circus_in_Hogan's_Alley.gif"]),
        ]),
        ("Buster Brown", 1902, "Richard F. Outcault", "en", False, [
            (1, "Buster and Tige", ["Busterbrown15.jpg", "Buster_Brown_et_Tige.png"]),
            (2, "Buster Brown 1905", ["Buster_Brown.png", "Buster_Brown_valentine.jpg"]),
        ]),
        ("The Katzenjammer Kids", 1897, "Rudolph Dirks", "en", False, [
            (1, "The Kids in 1897", ["Katzenjammer_Kids_(1897-12-12).jpg", "Katzenjammer1901.jpg"]),
            (2, "The Kids in 1922", ["Katzenjammer_Kids_1922.jpg"]),
        ]),
        ("Krazy Kat", 1913, "George Herriman", "en", False, [
            (1, "Krazy Kat 1913", ["Krazy_Kat,_October_28,_1913.png"]),
            (2, "Krazy Kat 1922", ["1922_0121_krazykat_det_650.jpg", "Offissa_Pupp_-_January_28,_1922_(cropped).jpg"]),
        ]),
        ("Max und Moritz", 1865, "Wilhelm Busch", "de", False, [
            (1, "Erster Teil", ["Max_und_Moritz_(Busch)_014.png", "Max_und_Moritz_(Busch)_029.png"]),
            (2, "Zweiter Teil", ["Max_und_Moritz_(Busch)_045.png", "Max_und_Moritz_(Busch)_057.png"]),
            (3, "Dritter Teil", ["Max_und_Moritz_(Busch)_076.png", "Max_und_Moritz_(Busch)_092.png"]),
        ]),
        ("Histoire de M. Cryptogame", 1845, "Rodolphe Töpffer", "fr", False, [
            (1, "Histoire de M. Cryptogame", ["Toepffer_Cryptogame_13.png"]),
        ]),
    ],
    "manga": [
        ("Hokusai Manga", 1814, "Katsushika Hokusai", "ja", True, [
            (1, "Volume 1 (1814)", ["Hokusai_Manga_01.jpg", "Hokusaimanga_vol1_okuzuke.jpg", "Hokusaimanga_vol1_nesoberuotoko.jpg"]),
            (3, "Volume 3 (1815)", ["Hokusai_Manga_03.jpg", "Hokusaimanga_vol3_title.jpg"]),
            (4, "Volume 4 (1816)", ["HOKUSAI_manga-IV.jpg"]),
            (5, "Volume 5 (1816)", ["Hokusai_Manga_05.jpg"]),
            (8, "Volume 8 (1818)", ["Hokusaimanga_vol8_kyouga_katsushika_huri.jpg"]),
        ]),
    ],
}

# one-shots without a series: creator, title, year (or None), language, [files]; they show as single covers
ONESHOTS = [
    ("Richard F. Outcault", "I Want You to Be My Valentine", None, "en", ["Buster_Brown_valentine.jpg"]),
    ("Richard F. Outcault", "A Merry Xmas", 1906, "en", ["Buster_Brown_Christmas_postcard_1906.jpg"]),
    ("Wilhelm Busch", "Jaja, das kommt von das", None, "de", ["Jaja,_das_kommt_von_das.jpg"]),
]


def all_files():
    seen = []
    for series in LIBRARIES.values():
        for _, _, _, _, _, vols in series:
            for _, _, files in vols:
                for f in files:
                    if f not in seen:
                        seen.append(f)
    for *_, files in ONESHOTS:
        seen += [f for f in files if f not in seen]
    return seen
