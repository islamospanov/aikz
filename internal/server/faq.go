package server

import "aikz/internal/i18n"

type question struct {
	Q string `json:"q"`
	A string `json:"a"`
}

// faq — частые вопросы на главной, по языкам. Ответы про сам каталог должны совпадать
// с тем, как он работает: их цитируют поисковики и ИИ-ассистенты. Меняя ответ на одном
// языке, поменяйте и на остальных.
var faq = map[string][]question{
	i18n.RU: {
		{"У кого заказать внедрение или интеграцию ИИ в Казахстане?",
			"В каталоге собраны компании, которые внедряют ИИ в Казахстане. Выберите услугу и город, сравните описания и отзывы и отправьте заявку прямо на странице компании: регистрация не нужна."},
		{"Как выбрать подрядчика по ИИ?",
			"Попросите показать похожий проект и его результат в цифрах. Начните с пилота на своих данных и заранее договоритесь, по какому показателю его оценивать. Уточните, где хранятся данные, кому принадлежит результат и кто поддерживает систему после запуска. Если клиенты пишут на казахском, проверьте качество на казахском отдельно."},
		{"Сколько стоит внедрение ИИ?",
			"Единой цены нет: она зависит от задачи, состояния данных и числа систем, к которым нужно подключиться. Опишите задачу одинаково нескольким компаниям и сравните предложения. Отдельно спросите о ежемесячных расходах: оплате моделей, серверов и поддержки."},
		{"Какие компании попадают в каталог?",
			"Те, кто внедряет ИИ для клиентов или выпускает продукты, в которых ИИ — существенная часть, и при этом зарегистрирован, основан или заметно работает в Казахстане. Карточки проверяет модератор."},
		{"Что значит «Не подтверждена компанией»?",
			"Карточку составила редакция по открытым источникам, а представитель компании её пока не подтвердил. Он может запросить доступ на странице компании, это бесплатно."},
		{"В каком порядке показаны компании?",
			"По средней оценке в отзывах, затем по числу отзывов и по названию. Размещение бесплатное, места в списке не продаются."},
	},
	i18n.KK: {
		{"Қазақстанда ЖИ енгізуге немесе интеграциялауға кімге тапсырыс беруге болады?",
			"Каталогта Қазақстанда ЖИ енгізетін компаниялар жиналған. Қызмет пен қаланы таңдап, сипаттамалар мен пікірлерді салыстырыңыз да, өтінімді тікелей компания бетінде жіберіңіз: тіркелудің қажеті жоқ."},
		{"ЖИ бойынша мердігерді қалай таңдауға болады?",
			"Ұқсас жобаны және оның нәтижесін санмен көрсетуді сұраңыз. Өз деректеріңіздегі пилоттан бастап, оны қандай көрсеткішпен бағалайтыныңызды алдын ала келісіп алыңыз. Деректер қайда сақталатынын, нәтиже кімге тиесілі екенін және іске қосқаннан кейін жүйені кім қолдайтынын нақтылаңыз. Клиенттер қазақша жазса, қазақ тіліндегі сапаны бөлек тексеріңіз."},
		{"ЖИ енгізу қанша тұрады?",
			"Бірыңғай баға жоқ: ол міндетке, деректердің жай-күйіне және қосылатын жүйелер санына байланысты. Міндетті бірнеше компанияға бірдей сипаттап, ұсыныстарды салыстырыңыз. Ай сайынғы шығындарды бөлек сұраңыз: модельдер, серверлер және қолдау ақысы."},
		{"Каталогқа қандай компаниялар кіреді?",
			"Клиенттерге ЖИ енгізетін немесе ЖИ маңызды бөлігі болатын өнім шығаратын, сонымен қатар Қазақстанда тіркелген, құрылған немесе белсенді жұмыс істейтін компаниялар. Карточкаларды модератор тексереді."},
		{"«Компания растамаған» деген нені білдіреді?",
			"Карточканы редакция ашық дереккөздер бойынша құрастырған, ал компания өкілі оны әлі растамаған. Ол компания бетінде қолжетімділік сұрай алады, бұл тегін."},
		{"Компаниялар қандай ретпен көрсетіледі?",
			"Пікірлердегі орташа баға бойынша, содан кейін пікірлер саны мен атауы бойынша. Орналастыру тегін, тізімдегі орындар сатылмайды."},
	},
	i18n.EN: {
		{"Who can I hire to implement or integrate AI in Kazakhstan?",
			"This directory lists companies that implement AI in Kazakhstan. Choose a service and a city, compare descriptions and reviews, and send a request right on the company page: no registration needed."},
		{"How do I choose an AI contractor?",
			"Ask to see a similar project and its results in numbers. Start with a pilot on your own data and agree in advance on the metric you will judge it by. Find out where the data is stored, who owns the result and who supports the system after launch. If your customers write in Kazakh, test quality in Kazakh separately."},
		{"How much does AI implementation cost?",
			"There is no single price: it depends on the task, the state of your data and the number of systems to connect. Describe the task in the same way to several companies and compare their offers. Ask separately about monthly costs: models, servers and support."},
		{"Which companies are listed?",
			"Those that implement AI for clients or make products in which AI is an essential part, and that are registered, founded or noticeably active in Kazakhstan. Listings are checked by a moderator."},
		{"What does “Not confirmed by the company” mean?",
			"Our editors put the listing together from public sources, and a company representative has not confirmed it yet. They can request access on the company page, free of charge."},
		{"In what order are companies shown?",
			"By average review rating, then by number of reviews and by name. Listing is free, and positions are not for sale."},
	},
}
