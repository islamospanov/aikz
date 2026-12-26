-- Kazakh and English. If a translation is empty, the Russian text is shown.
ALTER TABLE categories
    ADD COLUMN name_kk  text NOT NULL DEFAULT '',
    ADD COLUMN name_en  text NOT NULL DEFAULT '',
    ADD COLUMN intro_kk text NOT NULL DEFAULT '',
    ADD COLUMN intro_en text NOT NULL DEFAULT '';
UPDATE categories SET name_kk = v.name_kk, name_en = v.name_en, intro_kk = v.intro_kk, intro_en = v.intro_en FROM (VALUES
    ('chatbots', 'Чат-боттар мен ассистенттер', 'Chatbots and assistants',
        'Сайтқа, WhatsApp пен Telegram-ға, колл-орталыққа арналған ассистенттер: клиенттерге жауап береді, тапсырыс қабылдайды, күрделі сұрақтарды операторға бағыттайды. Орындаушы таңдағанда боттың қазақша және аралас тілде қалай жауап беретінін тексеріңіз.',
        'Assistants for websites, WhatsApp, Telegram and call centers: they answer customers, take orders and hand complex questions over to a person. Before choosing a contractor, check how the bot handles Kazakh and mixed Kazakh-Russian speech.'),
    ('genai', 'Генеративті ЖИ және LLM', 'Generative AI and LLMs',
        'Тілдік модельдерді өнімдер мен ішкі жүйелерге енгізу: білім қорынан іздеу (RAG), ЖИ агенттері, мәтін мен сурет жасау. Деректер қайда өңделетінін және жауап сапасы қалай өлшенетінін алдын ала келісіп алыңыз.',
        'Building language models into products and internal systems: knowledge base search (RAG), AI agents, text and image generation. Agree in advance on where data is processed and how answer quality is measured.'),
    ('automation', 'Процестерді автоматтандыру', 'Process automation',
        'ЖИ қайталанатын жұмысты өзіне алады: өтінімдерді сұрыптайды, CRM мен 1С карточкаларын толтырады, есеп дайындайды. Үнемделген уақытты есептеу оңай болатын бір процестен бастаңыз.',
        'AI takes over repetitive work: sorting requests, filling in CRM and 1C records, preparing reports. Start with a single process where the time saved is easy to measure.'),
    ('vision', 'Компьютерлік көру', 'Computer vision',
        'Фото мен бейнеден тану: ақауды бақылау, тауарлар мен адамдарды санау, қауіпсіздік техникасы, көлік нөмірлері. Орнатылған камералар жарай ма және деректеріңізді белгілеу қажет пе, соны нақтылаңыз.',
        'Recognition in photos and video: defect control, counting goods and people, workplace safety, license plates. Ask whether your existing cameras will do and whether your data needs labeling.'),
    ('speech', 'Сөйлеу технологиялары', 'Speech technology',
        'Сөйлеуді тану және синтездеу: қоңырауларды мәтінге айналдыру, дауыстық роботтар, мәтінді дыбыстау. Дәлдікті өз жазбаларыңызда, қазақша мен орысшаны бөлек тексеруді сұраңыз.',
        'Speech recognition and synthesis: call transcription, voice bots, voice-over. Ask for an accuracy test on your own recordings, with Kazakh and Russian measured separately.'),
    ('analytics', 'Аналитика және болжау', 'Analytics and forecasting',
        'Сұранысты, клиенттердің кетуін және тәуекелді болжау, ауытқуларды табу, ұсыныстар. Орындаушыға деректер тарихы керек болады, сондықтан алдымен не жиналғанын және қандай түрде сақталғанын анықтаңыз.',
        'Forecasting demand, churn and risk, detecting anomalies, making recommendations. The contractor will need historical data, so first find out what you have collected and in what form.'),
    ('nlp', 'Мәтіндер мен құжаттарды өңдеу', 'Text and document processing',
        'Шарттардан, шоттардан және өтініштерден деректер алу, хаттарды жіктеу, мұрағаттан іздеу. Бағалау үшін сапасы нашар сканерленген көшірмелерді де қосып, типтік құжаттар жинағын дайындаңыз.',
        'Extracting data from contracts, invoices and inquiries, classifying emails, searching archives. To evaluate a solution, prepare a set of typical documents, including poor scans.'),
    ('consulting', 'Консалтинг және оқыту', 'Consulting and training',
        'Енгізуге дейінгі көмек: ЖИ қай жерде өзін ақтайды, қандай деректер керек, нені дайын күйінде сатып алған, нені әзірлеген дұрыс. Қызметкерлерді ЖИ-мен жұмыс істеуге үйрету де осы бөлімде.',
        'Help before implementation: where AI will pay off, what data is needed, what to buy off the shelf and what to build. This also covers training staff to work with AI.')
) AS v (slug, name_kk, name_en, intro_kk, intro_en) WHERE categories.slug = v.slug;

ALTER TABLE news
    ADD COLUMN title_kk   text NOT NULL DEFAULT '',
    ADD COLUMN title_en   text NOT NULL DEFAULT '',
    ADD COLUMN summary_kk text NOT NULL DEFAULT '',
    ADD COLUMN summary_en text NOT NULL DEFAULT '';

-- Email language: the one the person last used to sign in to the site.
ALTER TABLE users ADD COLUMN lang text NOT NULL DEFAULT 'ru' CHECK (lang IN ('ru', 'kk', 'en'));
