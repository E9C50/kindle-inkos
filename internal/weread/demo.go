package weread

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DemoBooks provides rich sample books so users can immediately experience the
// native 300 PPI Chinese e-ink reader (pagination, TOC, Aa typography, gestures,
// and Pull-Down Control Center) even before scanning WeChat QR code.
func DemoBooks() []Book {
	return []Book{
		{
			BookID:       "demo_inkos_guide",
			Title:        "墨水屏极简主义与专注力",
			Author:       "KindleInkOS 内置样章",
			ProgressPct:  24,
			LastReadTime: time.Now().Unix(),
			Format:       "demo",
		},
		{
			BookID:       "demo_shiji",
			Title:        "史记选读 · 刺客列传",
			Author:       "司马迁",
			ProgressPct:  62,
			LastReadTime: time.Now().Unix() - 3600,
			Format:       "demo",
		},
		{
			BookID:       "demo_design",
			Title:        "设计心理学 · 好设计的十条原则",
			Author:       "Dieter Rams / 节选",
			ProgressPct:  10,
			LastReadTime: time.Now().Unix() - 7200,
			Format:       "demo",
		},
	}
}

func DemoCatalog(bookID string) []Chapter {
	switch bookID {
	case "demo_shiji":
		return []Chapter{
			{ChapterUID: 1, ChapterIdx: 1, Title: "第一章 荆轲入秦", WordCount: 680},
			{ChapterUID: 2, ChapterIdx: 2, Title: "第二章 易水送别", WordCount: 540},
		}
	case "demo_design":
		return []Chapter{
			{ChapterUID: 1, ChapterIdx: 1, Title: "少，但是更好（Less, but better）", WordCount: 620},
			{ChapterUID: 2, ChapterIdx: 2, Title: "为电子纸而设计的克制美学", WordCount: 510},
		}
	default:
		return []Chapter{
			{ChapterUID: 1, ChapterIdx: 1, Title: "第一章 为什么电子纸适合深度阅读", WordCount: 820},
			{ChapterUID: 2, ChapterIdx: 2, Title: "第二章 脱离原生系统后的极致低功耗", WordCount: 740},
			{ChapterUID: 3, ChapterIdx: 3, Title: "第三章 微信读书原生阅读体验指南", WordCount: 650},
		}
	}
}

func DemoChapterContent(bookID string, ch Chapter) *ChapterContent {
	var paras []Paragraph
	switch bookID {
	case "demo_shiji":
		if ch.ChapterUID == 2 {
			paras = []Paragraph{
				{Text: "第二章 易水送别", IsHeading: true},
				{Text: "太子及宾客知其事者，皆白衣冠以送之。至易水之上，既祖，取道，高渐离击筑，荆轲和而歌，为变徵之声，士皆垂泪涕泣。"},
				{Text: "又前而为歌曰：“风萧萧兮易水寒，壮士一去兮不复还！”复为羽声慷慨，士皆瞋目，发尽上指冠。于是荆轲就车而去，终已不顾。"},
				{Text: "既至秦，持千金之资币物，厚遗秦王宠臣中庶子蒙嘉。嘉为先言于秦王曰：“燕王诚振怖大王之威，不敢举兵以逆军吏，愿举国为内臣，比诸侯之列，给贡职如郡县，而得奉守先王之宗庙。”"},
				{Text: "在 300 PPI 的电子墨水屏上阅读古籍，每一个笔画都如同铅字压印在纸面之上。您可以轻触右侧翻页、轻触中央呼出官方风格工具栏，或从顶部下滑随时调节前光亮度与夜间反色。"},
			}
		} else {
			paras = []Paragraph{
				{Text: "第一章 荆轲入秦", IsHeading: true},
				{Text: "荆轲者，卫人也。其先乃齐人，徙于卫，卫人谓之庆卿。而之燕，燕人谓之荆卿。荆卿好读书击剑，以术说卫元君，卫元君不用。"},
				{Text: "其后秦伐魏，置东郡，徙卫元君之支属于野王。荆轲尝游过榆次，与盖聂论剑，盖聂怒而目之。荆轲出，人或言复召荆卿。盖聂曰：“曩者吾与论剑有不称者，吾目之；试往，是宜去，不敢留。”使使往之主人，荆卿则已驾而去榆次矣。"},
				{Text: "使者还报，盖聂曰：“固去也，吾曩者目摄之！”荆轲游于邯郸，鲁句践与荆轲博，争道，鲁句践怒而叱之，荆轲嘿而逃去，遂不复会。"},
				{Text: "荆轲既至燕，爱燕之狗屠及善击筑者高渐离。荆轲嗜酒，日与狗屠及高渐离饮于燕市，酒酣以往，高渐离击筑，荆轲和而歌于市中，相乐也，已而相泣，旁若无人者。"},
			}
		}
	case "demo_design":
		paras = []Paragraph{
			{Text: ch.Title, IsHeading: true},
			{Text: "好的设计是克制的。它不应该喧宾夺主，而应当退到内容背后，像一张安静的纸，让文字、时间与信息自然浮现。"},
			{Text: "在 Kindle Paperwhite 3 的 1072×1448 分辨率屏幕下，纯白底色与锐利黑墨构成极高的对比度。每一处留白都不是浪费，而是让视线得以呼吸的节奏。"},
			{Text: "KindleInkOS 将整机常驻内存压缩至原厂框架的零头，并在静止时彻底停止 CPU 消耗。您可以点击屏幕中央打开「Aa 排版设置」，实时调整字号、行距、页边距与夜间黑底反色模式。"},
		}
	default:
		switch ch.ChapterUID {
		case 2:
			paras = []Paragraph{
				{Text: "第二章 脱离原生系统后的极致低功耗", IsHeading: true},
				{Text: "传统电子书设备运行着庞大的 Java 虚拟机与后台索引服务，即便只是安静地展示一个时钟或阅读一页文字，也在持续消耗内存与电量。"},
				{Text: "KindleInkOS 保留了原厂 Linux 3.0.35 内核对 EPDC 墨水屏波形与 MAX77696 电源管理芯片的精细调校，但在用户空间完全接管了开机启动流程，不再拉起亚马逊原生界面框架。"},
				{Text: "翻页时直接通过 /dev/fb0 与 MXCFB_SEND_UPDATE 发送局部 DU 波形刷新，延迟极低且无全屏黑闪；每隔固定页数自动触发一次 GC16 全局刷新清除残影，兼顾流畅度与纸质观感。"},
			}
		case 3:
			paras = []Paragraph{
				{Text: "第三章 微信读书原生阅读体验指南", IsHeading: true},
				{Text: "本阅读器完全基于 Go 语言自研，直接对接微信读书官方接口，无需依赖 KOReader 或任何第三方阅读软件。"},
				{Text: "操作手势与 Kindle 官方系统保持一致：轻触屏幕右侧或向左滑动翻至下一页；轻触左侧或向右滑动返回上一页；轻触屏幕中央呼出顶/底阅读工具栏（支持章节目录跳转、Aa 字号/行距/页边距排版设置）；从顶部向下滑动即可随时拉出全局控制中心，调节前光亮度、飞行模式、Wi-Fi 与夜间反色。"},
				{Text: "返回微信读书书架后，点击「微信扫码登录」并用手机微信扫描屏幕上的二维码，即可同步您的真实云端书架、章节正文与阅读进度。"},
			}
		default:
			paras = []Paragraph{
				{Text: "第一章 为什么电子纸适合深度阅读", IsHeading: true},
				{Text: "现代人的注意力每天都在被发光屏幕切割成无数碎片。消息提醒、红点角标与高频动画不断劫持多巴胺，让我们越来越难以沉浸在一段超过十分钟的连续思考里。"},
				{Text: "电子墨水屏之所以迷人，是因为它本身不发光，只依靠环境光反射成像。微胶囊里的黑白粒子一旦排列就位，即便彻底切断电源，字迹依然清晰地停留在纸面上。"},
				{Text: "当你把一台闲置的 Kindle Paperwhite 3 改造成纯粹的个人终端：放在书桌旁时，它是安静克制的时钟、天气、日程、AI 额度与服务器状态看板；拿在手里时，它是一台零打扰、支持微信读书与本地电子书的极简阅读器。"},
				{Text: "现在请试试原生手势：点击屏幕右半边翻到下一页，点击屏幕中间呼出阅读菜单与「Aa 排版设置」，或从屏幕最上方往下滑动拉出全局控制中心。"},
			}
		}
	}
	return &ChapterContent{
		BookID:     bookID,
		ChapterUID: ch.ChapterUID,
		Title:      ch.Title,
		Paragraphs: paras,
		FetchedAt:  time.Now(),
	}
}

// ScanLocalBooks discovers local .txt and .epub books in /mnt/us/documents or ./books.
func ScanLocalBooks(dirs []string) []Book {
	var out []Book
	seen := map[string]bool{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".txt" && ext != ".epub" {
				continue
			}
			if strings.EqualFold(e.Name(), "JAILBROKEN.txt") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if seen[full] {
				continue
			}
			seen[full] = true
			title := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			out = append(out, Book{
				BookID:    "local:" + safeName(e.Name()),
				Title:     title,
				Author:    "本地 " + strings.ToUpper(strings.TrimPrefix(ext, ".")),
				Format:    "local",
				LocalPath: full,
			})
		}
	}
	return out
}

// LoadLocalBook reads a local .txt or .epub file into chapters cleanly in pure Go.
func LoadLocalBook(book Book) ([]Chapter, []*ChapterContent, error) {
	ext := strings.ToLower(filepath.Ext(book.LocalPath))
	if ext == ".epub" {
		return loadLocalEPUB(book)
	}
	raw, err := os.ReadFile(book.LocalPath)
	if err != nil {
		return nil, nil, err
	}
	paras := ExtractParagraphs(string(raw), true)
	// Chunk long TXT files into ~120-paragraph readable chapters for fast pagination on 512MB KPW3
	const chunkSize = 120
	var chaps []Chapter
	var contents []*ChapterContent
	for i := 0; i < len(paras); i += chunkSize {
		end := i + chunkSize
		if end > len(paras) {
			end = len(paras)
		}
		idx := len(chaps) + 1
		title := fmt.Sprintf("第 %d 节", idx)
		ch := Chapter{ChapterUID: idx, ChapterIdx: idx, Title: title}
		chaps = append(chaps, ch)
		contents = append(contents, &ChapterContent{
			BookID:     book.BookID,
			ChapterUID: idx,
			Title:      title,
			Paragraphs: paras[i:end],
		})
	}
	if len(chaps) == 0 {
		chaps = []Chapter{{ChapterUID: 1, ChapterIdx: 1, Title: book.Title}}
		contents = []*ChapterContent{{BookID: book.BookID, ChapterUID: 1, Title: book.Title, Paragraphs: []Paragraph{{Text: "（空文档）"}}}}
	}
	return chaps, contents, nil
}

func loadLocalEPUB(book Book) ([]Chapter, []*ChapterContent, error) {
	zr, err := zip.OpenReader(book.LocalPath)
	if err != nil {
		return nil, nil, err
	}
	defer zr.Close()

	var htmlFiles []*zip.File
	for _, f := range zr.File {
		low := strings.ToLower(f.Name)
		if strings.HasSuffix(low, ".xhtml") || strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm") {
			htmlFiles = append(htmlFiles, f)
		}
	}
	sort.Slice(htmlFiles, func(i, j int) bool { return htmlFiles[i].Name < htmlFiles[j].Name })

	var chaps []Chapter
	var contents []*ChapterContent
	for _, f := range htmlFiles {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(rc, 4*1024*1024))
		_ = rc.Close()
		paras := ExtractParagraphs(string(data), false)
		if len(paras) == 0 {
			continue
		}
		idx := len(chaps) + 1
		title := fmt.Sprintf("第 %d 章", idx)
		if paras[0].IsHeading && len([]rune(paras[0].Text)) <= 36 {
			title = paras[0].Text
		}
		chaps = append(chaps, Chapter{ChapterUID: idx, ChapterIdx: idx, Title: title})
		contents = append(contents, &ChapterContent{
			BookID:     book.BookID,
			ChapterUID: idx,
			Title:      title,
			Paragraphs: paras,
		})
	}
	if len(chaps) == 0 {
		return nil, nil, fmt.Errorf("未在 EPUB 中解析到可读章节")
	}
	return chaps, contents, nil
}
