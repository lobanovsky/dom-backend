package model

// Фильтры списков: nil — фильтр не задан.

type OrganizationFilter struct {
	Deleted bool // true — только удалённые (корзина), false — только действующие
	Kind    *string
}

type BuildingFilter struct {
	Deleted        bool // true — только удалённые (корзина), false — только действующие
	OrganizationID *int64
	Kind           *string
}

type PremisesFilter struct {
	Deleted    bool // true — только удалённые (корзина), false — только действующие
	BuildingID *int64
	Kind       *string
	Number     *string
	Q          *string // начало номера помещения или слова из ФИО/названия действующего собственника (для поиска при вводе)
}

type PersonFilter struct {
	Deleted        bool // true — только удалённые (корзина), false — только действующие
	LastName       *string
	Phone          *string
	Q              *string // подстрока в ФИО или телефоне
	ResidentStatus *string
}

type LegalEntityFilter struct {
	Deleted bool // true — только удалённые (корзина), false — только действующие
	INN     *string
	Q       *string // подстрока в названии или ИНН
}

type OwnershipFilter struct {
	Deleted       bool // true — только удалённые (корзина), false — только действующие
	PremisesID    *int64
	PersonID      *int64
	LegalEntityID *int64
}

type ResidencyFilter struct {
	Deleted        bool // true — только удалённые (корзина), false — только действующие
	PremisesID     *int64
	PersonID       *int64
	RelatedOwnerID *int64
}

type AccountFilter struct {
	Contains   bool // поиск по фрагменту номера
	ExcludeID  *int64
	Deleted    bool // true — только удалённые (корзина), false — только действующие
	PremisesID *int64
	Number     *string
	Q          *string // по умолчанию начало номера лицевого счёта
	Status     *string
	Purpose    *string
}

type AccountHolderFilter struct {
	Deleted       bool // true — только удалённые (корзина), false — только действующие
	AccountID     *int64
	PersonID      *int64
	LegalEntityID *int64
}

type BankAccountFilter struct {
	Deleted        bool // true — только удалённые (корзина), false — только действующие
	OrganizationID *int64
	IsSpecial      *bool
	Active         *bool // вычисляется по периоду действия на сегодня
}

type PaymentCategoryFilter struct {
	Deleted   bool
	Direction *string
}

type PaymentRegistryFilter struct {
	Deleted       bool
	BankAccountID *int64
	DateFrom      *Date // по дате реестра
	DateTo        *Date
	Q             *string // подстрока в имени файла или номере реестра
	NoPayment     bool    // только реестры без платежа в выписке
}

type IncomingPaymentFilter struct {
	Deleted           bool
	BankAccountID     *int64
	RegistryID        *int64
	StatementID       *int64
	PersonalAccountID *int64
	CategoryID        *int64
	DateFrom          *Date
	DateTo            *Date
	AmountFrom        *float64
	AmountTo          *float64
	Q                 *string // подстрока в плательщике, назначении, комментарии, номере документа
	Unlinked          bool    // только без лицевого счёта и категории
	AccountLinked     bool    // только привязанные к лицевому счёту
	Attention         bool    // только платежи с флагом «обратить внимание»
	Export            *string // pending — ещё не выгружены в реестр, done — выгружены
	// Скрыть строки реестров, у которых найден платёж из выписки: он уже показывает их суммой.
	HideRegistryDetails bool
}

type PaymentExportFilter struct {
	Deleted       bool
	BankAccountID *int64
}

type OutgoingPaymentFilter struct {
	Deleted              bool
	BankAccountID        *int64
	StatementID          *int64
	CategoryID           *int64
	ExcludedCategoryIDs  []int64
	ExcludeUncategorized bool
	DateFrom             *Date
	DateTo               *Date
	AmountFrom           *float64
	AmountTo             *float64
	Q                    *string // подстрока в получателе, назначении, комментарии, номере документа
	Unlinked             bool    // только платежи без категории
}

// AssignmentScope — какие входящие платежи участвуют в определении лицевых счетов (те же фильтры, что у списка платежей).
type AssignmentScope struct {
	BankAccountID        *int64   `json:"bank_account_id,omitempty"`
	RegistryID           *int64   `json:"registry_id,omitempty"`
	StatementID          *int64   `json:"statement_id,omitempty"`
	CategoryID           *int64   `json:"category_id,omitempty"`
	ExcludedCategoryIDs  []int64  `json:"exclude_category_ids,omitempty"`
	Unlinked             bool     `json:"unlinked,omitempty"`
	ExcludeUncategorized bool     `json:"exclude_uncategorized,omitempty"`
	DateFrom             *Date    `json:"date_from,omitempty"`
	DateTo               *Date    `json:"date_to,omitempty"`
	AmountFrom           *float64 `json:"amount_from,omitempty"`
	AmountTo             *float64 `json:"amount_to,omitempty"`
	Q                    *string  `json:"q,omitempty"`
}

type MeterFilter struct {
	Deleted               bool    // true — только удалённые (корзина), false — только действующие
	Scope                 *string // common — общедомовые, individual — в помещениях
	BuildingID            *int64  // счётчики дома и счётчики его помещений
	PremisesID            *int64
	Resource              *string
	Active                *bool
	ReadingPeriod         *Date
	HasReading            *bool
	ManualReadingRequired *bool
	Broken                *bool
	Q                     *string // подстрока в номере или названии счётчика
	PremisesNumber        *string // точный номер помещения (без учёта регистра)
}

type MeterReadingFilter struct {
	Deleted  bool // true — только удалённые (корзина), false — только действующие
	MeterID  *int64
	Period   *Date // расчётный месяц
	DateFrom *Date
	DateTo   *Date
}

type ServiceFilter struct {
	Deleted        bool // true — только удалённые (корзина), false — только действующие
	OrganizationID *int64
	Kind           *string
	CalcMethod     *string
	AccountPurpose *string
	TariffID       *int64
	Active         *bool
	Q              *string // подстрока в названии
}

type TariffFilter struct {
	Deleted        bool // true — только удалённые (корзина), false — только действующие
	OrganizationID *int64
	Unit           *string
	Q              *string // подстрока в названии
}

type TariffPriceFilter struct {
	Deleted  bool // true — только удалённые (корзина), false — только действующие
	TariffID *int64
}

type ServiceTariffFilter struct {
	Deleted   bool // true — только удалённые (корзина), false — только действующие
	ServiceID *int64
}

type ServiceNormFilter struct {
	Deleted    bool // true — только удалённые (корзина), false — только действующие
	ServiceID  *int64
	BuildingID *int64
}

type AccountServiceFilter struct {
	Deleted    bool // true — только удалённые (корзина), false — только действующие
	AccountID  *int64
	ServiceID  *int64
	PremisesID *int64
	BuildingID *int64
	ActiveOn   *Date // назначения, действующие в этот день
}
