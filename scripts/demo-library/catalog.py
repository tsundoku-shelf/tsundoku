"""The demo book catalogue: real metadata, a Wikipedia article whose infobox shows the first-edition
cover (public domain, hosted on Wikimedia Commons), and an optional Project Gutenberg number for the text.

page, title, author, sort name, language, year, series, number, gutenberg id, blurb
Books without a Commons cover (page None) get a generated typographic cover (colours in COLORS at the end of the file). Plain
title pages of first editions are not used as covers.
"""
O = "L. Frank Baum", "Baum, L. Frank"
D = "Arthur Conan Doyle", "Doyle, Arthur Conan"
T = "Edgar Rice Burroughs", "Burroughs, Edgar Rice"
V = "Jules Verne", "Verne, Jules"
W = "H. G. Wells", "Wells, H. G."
OZ, SH, TZ, BA, AN, VE = "Oz", "Sherlock Holmes", "Tarzan", "Barsoom", "Anne of Green Gables", "Voyages Extraordinaires"

BOOKS = [
    ("The_Wonderful_Wizard_of_Oz", "The Wonderful Wizard of Oz", *O, "en", 1900, OZ, 1, 55, "A Kansas girl and her dog are carried by a cyclone to a land of witches, a scarecrow, a tin woodman and a cowardly lion."),
    ("The_Marvelous_Land_of_Oz", "The Marvelous Land of Oz", *O, "en", 1904, OZ, 2, None, "The boy Tip runs away from the witch Mombi and sets out for the Emerald City with a pumpkin-headed man."),
    ("Ozma_of_Oz", "Ozma of Oz", *O, "en", 1907, OZ, 3, 33361, "Dorothy is washed ashore in the Land of Ev and meets the mechanical man Tik-Tok and the Hungry Tiger."),
    ("Dorothy_and_the_Wizard_in_Oz", "Dorothy and the Wizard in Oz", *O, "en", 1908, OZ, 4, None, "An earthquake swallows Dorothy and sends her to the Land of the Mangaboos."),
    ("The_Road_to_Oz", "The Road to Oz", *O, "en", 1909, OZ, 5, None, "Dorothy follows a road that leads, by many detours, to a birthday party in the Emerald City."),
    ("The_Emerald_City_of_Oz", "The Emerald City of Oz", *O, "en", 1910, OZ, 6, None, "Dorothy brings Aunt Em and Uncle Henry to live in Oz while the Nome King plots an invasion."),
    ("The_Patchwork_Girl_of_Oz", "The Patchwork Girl of Oz", *O, "en", 1913, OZ, 7, None, "A quilted girl comes to life and joins a quest for a cure for the Munchkin boy Ojo's uncle."),
    ("Tik-Tok_of_Oz", "Tik-Tok of Oz", *O, "en", 1914, OZ, 8, None, "Betsy Bobbin and Polychrome meet the Shaggy Man and the clockwork Tik-Tok."),
    ("The_Scarecrow_of_Oz", "The Scarecrow of Oz", *O, "en", 1915, OZ, 9, None, "Trot and Cap'n Bill are swept to Oz, where the Scarecrow comes to their aid."),
    ("Rinkitink_in_Oz", "Rinkitink in Oz", *O, "en", 1916, OZ, 10, None, "Prince Inga and the jolly King Rinkitink try to rescue Inga's parents from the Nome King."),
    ("The_Lost_Princess_of_Oz", "The Lost Princess of Oz", *O, "en", 1917, OZ, 11, None, "Ozma has vanished from the Emerald City, and the whole of Oz sets out to find her."),
    ("The_Tin_Woodman_of_Oz", "The Tin Woodman of Oz", *O, "en", 1918, OZ, 12, None, "The Tin Woodman goes looking for the girl he once loved."),
    ("The_Magic_of_Oz", "The Magic of Oz", *O, "en", 1919, OZ, 13, None, "The Munchkin boy Kiki Aru learns a magic word that turns him into anything he wants."),
    ("Glinda_of_Oz", "Glinda of Oz", *O, "en", 1920, OZ, 14, None, "Dorothy and Ozma are trapped on an island by two warring peoples; Glinda must save them."),

    ("A_Study_in_Scarlet", "A Study in Scarlet", *D, "en", 1887, SH, 1, None, "Dr. Watson meets Sherlock Holmes and is drawn into the case of a murder in a deserted house."),
    ("The_Sign_of_the_Four", "The Sign of the Four", *D, "en", 1890, SH, 2, None, "A mysterious treasure, a wooden-legged man and a case that gives Watson a wife."),
    ("The_Adventures_of_Sherlock_Holmes", "The Adventures of Sherlock Holmes", *D, "en", 1892, SH, 3, 1661, "Twelve cases of the consulting detective of Baker Street, told by his friend Dr. Watson."),
    ("The_Memoirs_of_Sherlock_Holmes", "The Memoirs of Sherlock Holmes", *D, "en", 1894, SH, 4, None, "More cases, ending in the struggle at the Reichenbach Falls."),
    ("The_Hound_of_the_Baskervilles", "The Hound of the Baskervilles", *D, "en", 1902, SH, 5, 2852, "A spectral hound haunts the Baskerville family on the moors of Devon, and Holmes is called in."),
    ("The_Valley_of_Fear", "The Valley of Fear", *D, "en", 1915, SH, 7, 3289, "A murder at a Sussex manor leads back to a secret society in a Pennsylvanian mining valley."),
    ("His_Last_Bow", "His Last Bow", *D, "en", 1917, SH, 8, None, "Seven cases, including the story in which Holmes serves his country on the eve of the First World War."),

    ("Tarzan_of_the_Apes", "Tarzan of the Apes", *T, "en", 1912, TZ, 1, 78, "The orphaned son of an English lord is raised by apes in the African jungle."),
    ("The_Return_of_Tarzan", "The Return of Tarzan", *T, "en", 1913, TZ, 2, None, "Tarzan leaves Africa for Paris, and returns to the jungle by way of the desert."),
    ("The_Beasts_of_Tarzan", "The Beasts of Tarzan", *T, "en", 1914, TZ, 3, None, "Tarzan's son is kidnapped, and the ape-man calls on his animal friends."),
    ("The_Son_of_Tarzan", "The Son of Tarzan", *T, "en", 1915, TZ, 4, 82, "Korak, the son of Tarzan, follows his father into the jungle."),
    ("Tarzan_and_the_Jewels_of_Opar", "Tarzan and the Jewels of Opar", *T, "en", 1916, TZ, 5, None, "Tarzan returns to the lost city of Opar and its treasure vaults."),
    ("Jungle_Tales_of_Tarzan", "Jungle Tales of Tarzan", *T, "en", 1919, TZ, 6, None, "Twelve episodes from the ape-man's boyhood."),

    ("A_Princess_of_Mars", "A Princess of Mars", *T, "en", 1917, BA, 1, None, "Confederate captain John Carter is transported to Mars, called Barsoom by its inhabitants."),
    ("The_Gods_of_Mars", "The Gods of Mars", *T, "en", 1918, BA, 2, None, "John Carter returns to Barsoom and finds the pilgrimage to the River Iss a cruel hoax."),
    ("The_Warlord_of_Mars", "The Warlord of Mars", *T, "en", 1919, BA, 3, None, "John Carter searches the poles of Mars for his lost princess."),
    ("Thuvia,_Maid_of_Mars", "Thuvia, Maid of Mars", *T, "en", 1920, BA, 4, None, "Carthoris, the son of John Carter, sets out to save the princess Thuvia."),
    ("The_Chessmen_of_Mars", "The Chessmen of Mars", *T, "en", 1922, BA, 5, None, "Gahan of Gathol and Tara of Helium are caught up in the living chess game of Bantoom."),

    ("Anne_of_Green_Gables", "Anne of Green Gables", "L. M. Montgomery", "Montgomery, L. M.", "en", 1908, AN, 1, None, "A talkative orphan girl arrives by mistake at Green Gables on Prince Edward Island."),
    ("Anne_of_Avonlea", "Anne of Avonlea", "L. M. Montgomery", "Montgomery, L. M.", "en", 1909, AN, 2, None, "Anne, sixteen, becomes the teacher at the Avonlea school."),

    ("The_Call_of_the_Wild", "The Call of the Wild", "Jack London", "London, Jack", "en", 1903, None, None, None, "A domesticated dog is stolen and sold into the sled teams of the Klondike gold rush."),
    ("White_Fang", "White Fang", "Jack London", "London, Jack", "en", 1906, None, None, None, "A wolf-dog born in the wild learns to live among men."),
    ("The_Sea-Wolf", "The Sea-Wolf", "Jack London", "London, Jack", "en", 1904, None, None, None, "A shipwrecked critic falls under the power of the brutal Captain Wolf Larsen."),
    ("The_Time_Machine", "The Time Machine", *W, "en", 1895, None, None, 35, "A Victorian inventor travels to the year 802,701 and finds the gentle Eloi and the underground Morlocks."),
    ("The_Island_of_Doctor_Moreau", "The Island of Doctor Moreau", *W, "en", 1896, None, None, None, "A shipwrecked man finds a doctor who is remaking animals into men."),
    ("The_Invisible_Man", "The Invisible Man", *W, "en", 1897, None, None, None, "A scientist who has made himself invisible terrorises a Sussex village."),
    ("The_War_of_the_Worlds", "The War of the Worlds", *W, "en", 1898, None, None, None, "Martians land in Surrey and the Victorian world is not ready."),
    ("The_First_Men_in_the_Moon", "The First Men in the Moon", *W, "en", 1901, None, None, None, "Two men travel to the Moon in a sphere that shields against gravity."),
    (None, "Pride and Prejudice", "Jane Austen", "Austen, Jane", "en", 1813, None, None, None, "Elizabeth Bennet and Mr. Darcy must overcome pride and first impressions."),
    (None, "Sense and Sensibility", "Jane Austen", "Austen, Jane", "en", 1811, None, None, 161, "Elinor and Marianne Dashwood learn that love asks for both good sense and feeling."),
    (None, "Emma", "Jane Austen", "Austen, Jane", "en", 1815, None, None, None, "A well-meaning young woman plays matchmaker in the village of Highbury."),
    ("Oliver_Twist", "Oliver Twist", "Charles Dickens", "Dickens, Charles", "en", 1838, None, None, None, "An orphan escapes the workhouse and falls in with a gang of London pickpockets."),
    ("A_Christmas_Carol", "A Christmas Carol", "Charles Dickens", "Dickens, Charles", "en", 1843, None, None, None, "Ebenezer Scrooge is visited by three spirits on Christmas Eve."),
    ("A_Tale_of_Two_Cities", "A Tale of Two Cities", "Charles Dickens", "Dickens, Charles", "en", 1859, None, None, 98, "London and Paris before and during the French Revolution."),
    (None, "Jane Eyre", "Charlotte Brontë", "Brontë, Charlotte", "en", 1847, None, None, None, "An orphaned governess falls in love with her employer, Mr. Rochester."),
    (None, "Wuthering Heights", "Emily Brontë", "Brontë, Emily", "en", 1847, None, None, None, "The passion of Heathcliff and Catherine on the Yorkshire moors."),
    ("The_Adventures_of_Tom_Sawyer", "The Adventures of Tom Sawyer", "Mark Twain", "Twain, Mark", "en", 1876, None, None, None, "A boy grows up on the Mississippi, whitewashing fences and finding treasure."),
    ("Adventures_of_Huckleberry_Finn", "Adventures of Huckleberry Finn", "Mark Twain", "Twain, Mark", "en", 1884, None, None, None, "Huck and the runaway Jim drift down the Mississippi on a raft."),
    ("The_Prince_and_the_Pauper", "The Prince and the Pauper", "Mark Twain", "Twain, Mark", "en", 1881, None, None, 1837, "A pauper boy and a prince swap places in Tudor London."),
    (None, "Treasure Island", "Robert Louis Stevenson", "Stevenson, Robert Louis", "en", 1883, None, None, None, "Young Jim Hawkins sails with Long John Silver in search of buried treasure."),
    (None, "Strange Case of Dr Jekyll and Mr Hyde", "Robert Louis Stevenson", "Stevenson, Robert Louis", "en", 1886, None, None, None, "A London lawyer investigates the link between a respected doctor and a violent stranger."),
    ("Kidnapped_(novel)", "Kidnapped", "Robert Louis Stevenson", "Stevenson, Robert Louis", "en", 1886, None, None, None, "David Balfour is sold into slavery and escapes across the Scottish Highlands."),
    ("Journey_to_the_Center_of_the_Earth", "Journey to the Centre of the Earth", *V, "en", 1864, VE, 3, 18857, "Professor Lidenbrock leads his nephew down an Icelandic volcano."),
    ("From_the_Earth_to_the_Moon", "From the Earth to the Moon", *V, "en", 1865, VE, 4, 83, "The Baltimore Gun Club decides to fire a cannon-ball at the Moon, and to go with it."),
    ("Around_the_World_in_Eighty_Days", "Around the World in Eighty Days", *V, "en", 1872, VE, 11, 103, "Phileas Fogg wagers half his fortune that he can circle the globe in eighty days."),
    ("The_Mysterious_Island", "The Mysterious Island", *V, "en", 1875, VE, 12, None, "Five castaways build a life on an uncharted island in the Pacific."),
    ("Dracula", "Dracula", "Bram Stoker", "Stoker, Bram", "en", 1897, None, None, None, "Jonathan Harker travels to Transylvania and finds a count who does not die."),
    (None, "Frankenstein", "Mary Shelley", "Shelley, Mary", "en", 1818, None, None, None, "A young scientist builds a living creature and flees from his creation."),
    ("Alice's_Adventures_in_Wonderland", "Alice's Adventures in Wonderland", "Lewis Carroll", "Carroll, Lewis", "en", 1865, None, None, None, "Alice follows a white rabbit down a hole into a world of nonsense."),
    ("The_Secret_Garden", "The Secret Garden", "Frances Hodgson Burnett", "Burnett, Frances Hodgson", "en", 1911, None, None, None, "A lonely girl finds a hidden garden at her uncle's manor on the Yorkshire moors."),
    ("The_Wind_in_the_Willows", "The Wind in the Willows", "Kenneth Grahame", "Grahame, Kenneth", "en", 1908, None, None, None, "Mole, Rat, Badger and Toad on the riverbank."),
    ("The_Jungle_Book", "The Jungle Book", "Rudyard Kipling", "Kipling, Rudyard", "en", 1894, None, None, None, "Mowgli, raised by wolves, learns the law of the jungle."),
    (None, "Moby Dick", "Herman Melville", "Melville, Herman", "en", 1851, None, None, 2701, "Call me Ishmael: the voyage of the whaling ship Pequod and Captain Ahab's pursuit of the white whale."),
    ("The_Trial", "Der Process", "Franz Kafka", "Kafka, Franz", "de", 1925, None, None, None, "Josef K. is arrested one morning and never learns the charge."),
    ("Effi_Briest", "Effi Briest", "Theodor Fontane", "Fontane, Theodor", "de", 1895, None, None, None, "Eine junge Frau wird früh verheiratet und scheitert an den Konventionen ihrer Zeit."),
    (None, "The Metamorphosis", "Franz Kafka", "Kafka, Franz", "en", 1915, None, None, 5200, "Gregor Samsa wakes one morning to find himself changed into a monstrous insect."),
    (None, "Grimms' Fairy Tales", "Brothers Grimm", "Grimm, Brothers", "en", 1812, None, None, 2591, "The collected household tales of Jacob and Wilhelm Grimm."),
    (None, "Faust: Der Tragödie erster Teil", "Johann Wolfgang von Goethe", "Goethe, Johann Wolfgang von", "de", 1808, None, None, 2229, "Der Gelehrte Heinrich Faust schließt einen Pakt mit Mephistopheles und begegnet Gretchen."),
]

COLORS = {
    "The Metamorphosis": ("#d9d2bf", "#1d1d1b", "#b3261e"),
    "Grimms' Fairy Tales": ("#3d5a3a", "#f1e8c9", "#d6a54a"),
    "Faust: Der Tragödie erster Teil": ("#3b1c2e", "#f0e2c4", "#c8963e"),
    "Pride and Prejudice": ("#e8d5d0", "#5a2a33", "#a05563"),
    "Emma": ("#d6e0d3", "#2f4a35", "#8a9a5b"),
    "Sense and Sensibility": ("#efe0d2", "#4a2f2a", "#b0705a"),
    "Jane Eyre": ("#2b3140", "#e9e1cc", "#b8872f"),
    "Wuthering Heights": ("#3a3f45", "#e5dfd0", "#9aa86b"),
    "Frankenstein": ("#1d2a26", "#dfe6d8", "#c9a227"),
    "Strange Case of Dr Jekyll and Mr Hyde": ("#2c2438", "#e8dcc0", "#c0392b"),
    "Treasure Island": ("#0f4c5c", "#f4e8c8", "#e0b252"),
    "Moby Dick": ("#173a52", "#eee5cc", "#d9d9d9"),
}
