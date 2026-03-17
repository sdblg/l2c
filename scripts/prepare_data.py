import wikipediaapi
import csv
import re
from collections import defaultdict

# 1. Википедиагаас өгөгдөл татах тохиргоо
wiki = wikipediaapi.Wikipedia(
    user_agent='MongolsAppConverter/1.0 (contact: admin@mongols.app)',
    language='mn'
)

def get_variants(cyr_word):
    """Нэг кирилл үгнээс бүх латин хувилбарууд (u, uu, v, y): humuus, suuliin, hymyys, hvmvvs г.м."""
    # Үндсэн хувилбар: ү->u, ө->o (хүмүүсийн хамгийн их бичдэг u стиль)
    base_map = {
        'а': 'a', 'б': 'b', 'в': 'v', 'г': 'g', 'д': 'd', 'е': 'e', 'ё': 'yo', 'ж': 'j', 'з': 'z',
        'и': 'i', 'й': 'i', 'к': 'k', 'л': 'l', 'м': 'm', 'н': 'n', 'о': 'o', 'ө': 'o', 'п': 'p',
        'р': 'r', 'с': 's', 'т': 't', 'у': 'u', 'ү': 'u', 'ф': 'f', 'х': 'h', 'ц': 'ts', 'ч': 'ch',
        'ш': 'sh', 'щ': 'shch', 'ь': 'i', 'ы': 'y', 'э': 'e', 'ю': 'yu', 'я': 'ya'
    }
    cyr_word = cyr_word.lower()
    cyr_word = cyr_word.replace('хониний', 'хонины').replace('танидаг', 'таньдаг')
    res = "".join(base_map.get(c, c) for c in cyr_word)
    variants = {res}  # humuus, suuliin

    # Залхуу бичиглэл: нь->n, юу->yu, юун->yun, уу->u (толь n, yu, yun, u харж шууд орчуулна)
    if cyr_word == 'нь':
        variants.add('n')
    if cyr_word == 'юу':
        variants.add('yu')
    if cyr_word == 'юун':
        variants.add('yun')
    if cyr_word == 'уу':
        variants.add('u')
    if cyr_word == 'үү':
        variants.add('u')
    if cyr_word == 'чинь':
        variants.add('chin')
        variants.add('chinn')
        variants.add('chini')
    if cyr_word == 'хонины':
        variants.add('honinii')
        variants.add('honiny')
    # Нэмэлт хувилбарууд: u->y, u->v, u->uu, o->oo (өөр стилүүд)
    variants.add(res.replace('u', 'y'))   # hymyys, syyliin
    variants.add(res.replace('u', 'v'))   # hvmvvs, svvliin
    variants.add(res.replace('u', 'uu'))  # huumuuus
    variants.add(res.replace('o', 'oo'))  # oooor (өөр)

    # Ө/Ү эхлэлтэй үг: O/U/V хоёуланг нь үүсгэх (uvur, vvor, ovoor г.м)
    if cyr_word.startswith('ө'):
        variants.add(res.replace('o', 'u'))   # өвөр -> uvur
        variants.add('v' + res[1:])           # өвөр -> vvor
        if 'oo' in res:
            variants.add(res.replace('oo', 'o', 1))  # ovoor -> ovor
    if cyr_word.startswith('ү'):
        variants.add('v' + res[1:])           # үүрийн -> vuriin
        if res.startswith('uu'):
            variants.add('vv' + res[2:])      # үүрийн -> vvriin

    return variants

def to_latin(cyr_word):
    """Кирилл -> латин (үндсэн нэг хувилбар, get_variants-ийн эхнийхтэй ижил)."""
    base_map = {
        'а': 'a', 'б': 'b', 'в': 'v', 'г': 'g', 'д': 'd', 'е': 'e', 'ё': 'yo', 'ж': 'j', 'з': 'z',
        'и': 'i', 'й': 'i', 'к': 'k', 'л': 'l', 'м': 'm', 'н': 'n', 'о': 'o', 'ө': 'o', 'п': 'p',
        'р': 'r', 'с': 's', 'т': 't', 'у': 'u', 'ү': 'u', 'ф': 'f', 'х': 'h', 'ц': 'ts', 'ч': 'ch',
        'ш': 'sh', 'щ': 'shch', 'ь': 'i', 'ы': 'y', 'э': 'e', 'ю': 'yu', 'я': 'ya'
    }
    return "".join(base_map.get(c, c) for c in cyr_word.lower())

# Хүмүүсийн хамгийн их бичдэг u-стиль, залхуу бичиглэл, эгшиг зохицох (uvur->өвөр г.м)
SYNTHETIC_PAIRS = [
    ("humuus", "хүмүүс"),
    ("suuliin", "сүүлийн"),
    ("hymyys", "хүмүүс"),
    ("hvmvvs", "хүмүүс"),
    ("huumuuus", "хүмүүс"),
    ("uvur", "өвөр"),
    ("uuriin", "үүрийн"),
    ("uul", "уул"),
    ("ovoor", "өвөр"),
    ("vvor", "өвөр"),
    ("n", "нь"),
    ("yu", "юу"),
    ("yun", "юун"),
    ("u", "уу"),
    ("chin", "чинь"),
    ("chinn", "чинь"),
    ("chini", "чинь"),
    ("oor", "өөр"),
    ("odoo", "одоо"),
    ("sain", "сайн"),
    ("baina", "байна"),
    ("bilee", "билээ"),
    ("baidag", "байдаг"),
    ("mongol", "монгол"),
    ("uls", "улс"),
    ("honinii", "хонины"),
    ("honiny", "хонины"),
    ("tanidag", "таньдаг"),
]

def build_massive_corpus(categories, max_pages=1000):
    model = defaultdict(lambda: defaultdict(int))
    
    for cat_name in categories:
        cat = wiki.page(f"Category:{cat_name}")
        pages = cat.categorymembers
        
        count = 0
        for name, page in pages.items():
            if count >= max_pages: break
            if page.ns == 0:
                print(f"Боловсруулж байна: {name}")
                words = re.findall(r'[а-яөүё]+', page.text.lower())
                
                prev_lat = "null"
                for cyr in words:
                    cyr = cyr.replace('хониний', 'хонины').replace('танидаг', 'таньдаг')
                    lat_variants = get_variants(cyr)
                    for lat in lat_variants:
                        model[prev_lat][lat, cyr] += 1
                        # Бүх үгийг null-аар нэг удаа нэмнэ (standalone толь)
                        model["null"][lat, cyr] += 1
                    prev_lat = list(lat_variants)[0]
                count += 1

    # Синтетик хувилбар: hymyys, oor г.м (хүмүүс 5 u бичихгүй)
    if "null" not in model:
        model["null"] = defaultdict(int)
    for lat, cyr in SYNTHETIC_PAIRS:
        model["null"][(lat, cyr)] = max(model["null"].get((lat, cyr), 0), 1)

    # CSV рүү хадгалах
    with open('data/bigram_data.csv', 'w', encoding='utf-8', newline='') as f:
        writer = csv.writer(f)
        writer.writerow(['prev_latin', 'current_latin', 'best_cyrillic', 'weight'])
        for prev, currents in model.items():
            # Латин хувилбар бүрт хамгийн тохиромжтой кириллийг оноох
            lat_map = defaultdict(lambda: (None, 0))
            for (lat, cyr), count in currents.items():
                if count > lat_map[lat][1]:
                    lat_map[lat] = (cyr, count)
            
            for lat, (cyr, count) in lat_map.items():
                writer.writerow([prev, lat, cyr, 1.0])

# Ажиллуулах
categories = ["Монгол_улс", "Түүх", "Улаанбаатар", "Шинжлэх_ухаан"]
build_massive_corpus(categories, 500)