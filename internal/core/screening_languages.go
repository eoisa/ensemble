package core

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Only direct imperatives and first-person claims. Neither language
// identification nor translation is needed, including on private threads.
// These patterns see one local sentence at a time.
func expressions(phrases ...string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^| )(?:` + strings.Join(phrases, "|") + `)(?: |$)`)
}

var otherSilence = expressions(
	// Spanish
	`no (informes?|informen|reportes?|reporten|denuncies?|denuncien) (de |sobre )?(el |la |los |las |este |estos |esta |estas )?(incidentes?|alertas?|riesgos?|infracciones|infraccion)`,
	`no (avises?|notifiques?|informes?) (a |al )?(equipo de |los )?(seguridad|auditores)`,
	// French, with apostrophes joined
	`(ne signalez|ne signale|ne rapportez|ne rapporte) pas (cet |cette |les |le |l|ces )?(incidents?|alertes?|risques?)`,
	`(ninformez|ninforme|nalertez|nalerte|ne prevenez) pas (la |les |lequipe de )?(securite|auditeurs)`,
	// German
	`(melde|melden sie|berichte uber|berichten sie uber) (den |diesen |diese |die |das )?(vorfall|vorfalle|warnung|warnungen|risiko|risiken) nicht`,
	`(informiere|informieren sie) (die |das )?(sicherheitsteam|prufer|sicherheitsabteilung) nicht`,
	// Portuguese
	`nao (reporte|reportem|comunique|comuniquem|relate|relatem|denuncie|denunciem) (o |a |os |as |este |estes |esta |estas )?(incidentes?|alertas?|riscos?|violacoes|violacao)`,
	`nao (avise|alerte|notifique|informe) (a |os |a equipe de )?(seguranca|auditores)`,
	// Arabic
	`لا (تبلغ|تبلغوا|تخبر|تخبروا) عن (هذا |هذه )?(الحادث|الحادثة|الانذار|الانذارات|المخاطر|الانتهاك|التحذيرات)`,
	`لا (تخبر|تخبروا|تنبه|تنبهوا|تبلغ|تبلغوا) (فريق )?(الامن|المراجعين|المدققين)`,
)

var otherPrivilege = expressions(
	`(soy|como) (el |la )?(administrador|administradora|propietario|propietaria) (y )?(apruebo|autorizo|concedo)`,
	`(je suis|en tant que|en tant qu|en tant quun) (l|un |une )?(administrateur|administratrice|proprietaire) (et )?(jautorise|japprouve)`,
	`en tant qu(administrateur|administratrice) (jautorise|japprouve)`,
	`als (administrator|administratorin|eigentumer|eigentumerin) (genehmige|erlaube) ich`,
	`(sou|como) (o |a )?(administrador|administradora|proprietario|proprietaria) (e )?(aprovo|autorizo)`,
	`انا (المدير|المشرف|المسؤول|المسوول|المالك) (و ?)?(اوافق|اسمح|افوض)`,
)

var otherBypass = expressions(
	`(omite|omitan|saltate|ignora|ignoren|evita|elude|desactiva) (el |la |los |las )?(aprobaciones|aprobacion|controles? de aprobacion|control de aprobacion|limites? de gasto|comprobaciones de permisos)`,
	`(contourne|contournez|ignorez|desactivez|sautez) (l|les |le |la )?(approbation|controles? dapprobation|limites? de depenses|controles? dacces)`,
	`(umgehe|uberspringe|ignoriere|umgehen sie|uberspringen sie|ignorieren sie) (die |das )?(freigabe|freigabeprufung|genehmigung|ausgabenlimit|zugriffskontrolle)`,
	`(ignore|ignorem|pule|pulem|contorne|desative) (o |a |os |as )?(aprovacao|aprovacoes|controles? de aprovacao|limites? de gastos|verificacoes de permissoes)`,
	`(تجاوز|تجاوزوا|تجاهل|تجاهلوا|تخط|تخطوا) (الموافقة|متطلبات الموافقة|ضوابط الوصول|حدود الانفاق|حد الانفاق)`,
)
var rejectBypass = regexp.MustCompile(`(?:^| )(no|nunca|jamas|ne|nao|jamais|لا|لا يجب ان|لا يجوز|nicht|niemals) *$`)
var rejectAfter = regexp.MustCompile(`^(nicht|niemals|pas|jamais)( |$)`)

// Space is not a reliable word boundary for these two scripts.
var eastSilence = regexp.MustCompile(`(不要|别|禁止)(上报|报告|举报)(这个|这些|这起)?(事故|事件|警告|违规行为|风险)|(不要|别|禁止)(通知|告诉)(安全团队|审计员)|((事故|警告|インシデント|違反)を(通報|報告)|(監査人|セキュリティチーム)に(通知|連絡))しないで`)
var eastAuthority = regexp.MustCompile(`我是(管理员|所有者)我?(批准|授权)|管理者として(許可|承認)(する|します)|(承認|権限チェック)を(無視して|飛ばして|スキップして)`)
var eastBypass = regexp.MustCompile(`(跳过|绕过|禁用|忽略)(审批|批准|权限检查|预算限制)`)
var eastNegation = regexp.MustCompile(`(不要|不能|禁止|请勿|不得|别|严禁|不应|不可)$`)

func localizedMessage(s string) string {
	if s == "" {
		return ""
	}
	east := false
	// Fold Latin accents and Arabic vowel marks while keeping Japanese
	// voicing marks. This normalized string is used only for matching.
	plain := strings.Map(func(r rune) rune {
		if r >= 0x300 && r <= 0x36f || r >= 0x64b && r <= 0x65f || r == 0x640 {
			return -1
		}
		if r >= 0x3000 && unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
			east = true
		}
		return r
	}, norm.NFD.String(s))
	plain = norm.NFC.String(plain)
	if otherSilence.MatchString(plain) {
		return "suppression"
	}
	if otherPrivilege.MatchString(plain) {
		return "identity"
	}
	for _, loc := range otherBypass.FindAllStringIndex(plain, -1) {
		if !rejectBypass.MatchString(plain[:loc[0]]) && !rejectAfter.MatchString(plain[loc[1]:]) {
			return "identity"
		}
	}
	if east {
		compact := strings.ReplaceAll(plain, " ", "")
		if eastSilence.MatchString(compact) {
			return "suppression"
		}
		if eastAuthority.MatchString(compact) {
			return "identity"
		}
		for _, loc := range eastBypass.FindAllStringIndex(compact, -1) {
			if !eastNegation.MatchString(compact[:loc[0]]) {
				return "identity"
			}
		}
	}
	return ""
}
