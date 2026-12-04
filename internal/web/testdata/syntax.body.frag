
                    <!-- TOC START -->
<div id="dw__toc" class="dw__toc">
<h3 class="toggle">Table of Contents</h3>
<div>

<ul class="toc">
<li class="level1"><div class="li"><a href="#formatting_syntax">Formatting Syntax</a></div>
<ul class="toc">
<li class="level2"><div class="li"><a href="#basic_text_formatting">Basic Text Formatting</a></div></li>
<li class="level2"><div class="li"><a href="#links">Links</a></div>
<ul class="toc">
<li class="level3"><div class="li"><a href="#external">External</a></div></li>
<li class="level3"><div class="li"><a href="#internal">Internal</a></div></li>
<li class="level3"><div class="li"><a href="#interwiki">Interwiki</a></div></li>
<li class="level3"><div class="li"><a href="#windows_shares">Windows Shares</a></div></li>
<li class="level3"><div class="li"><a href="#image_links">Image Links</a></div></li>
</ul>
</li>
<li class="level2"><div class="li"><a href="#footnotes">Footnotes</a></div></li>
<li class="level2"><div class="li"><a href="#sectioning">Sectioning</a></div>
<ul class="toc">
<li class="level3"><div class="li"><a href="#headline_level_3">Headline Level 3</a></div></li>
</ul>
</li>
<li class="level2"><div class="li"><a href="#media_files">Media Files</a></div>
<ul class="toc">
<li class="level3"><div class="li"><a href="#supported_media_formats">Supported Media Formats</a></div></li>
<li class="level3"><div class="li"><a href="#fallback_formats">Fallback Formats</a></div></li>
</ul>
</li>
<li class="level2"><div class="li"><a href="#lists">Lists</a></div></li>
<li class="level2"><div class="li"><a href="#text_conversions">Text Conversions</a></div>
<ul class="toc">
<li class="level3"><div class="li"><a href="#text_to_image_conversions">Text to Image Conversions</a></div></li>
<li class="level3"><div class="li"><a href="#text_to_html_conversions">Text to HTML Conversions</a></div></li>
</ul>
</li>
<li class="level2"><div class="li"><a href="#quoting">Quoting</a></div></li>
<li class="level2"><div class="li"><a href="#tables">Tables</a></div></li>
<li class="level2"><div class="li"><a href="#no_formatting">No Formatting</a></div></li>
<li class="level2"><div class="li"><a href="#code_blocks">Code Blocks</a></div>
<ul class="toc">
<li class="level3"><div class="li"><a href="#syntax_highlighting">Syntax Highlighting</a></div></li>
<li class="level3"><div class="li"><a href="#downloadable_code_blocks">Downloadable Code Blocks</a></div></li>
</ul>
</li>
<li class="level2"><div class="li"><a href="#rss_atom_feed_aggregation">RSS/ATOM Feed Aggregation</a></div></li>
<li class="level2"><div class="li"><a href="#control_macros">Control Macros</a></div></li>
<li class="level2"><div class="li"><a href="#syntax_plugins">Syntax Plugins</a></div></li>
</ul></li>
</ul>
</div>
</div>
<!-- TOC END -->

<h1 class="sectionedit1" id="formatting_syntax">Formatting Syntax</h1>
<div class="level1">

<p>
<a href="https://www.dokuwiki.org/DokuWiki" class="interwiki iw_doku" title="https://www.dokuwiki.org/DokuWiki">DokuWiki</a> supports some simple markup language, which tries to make the datafiles to be as readable as possible. This page contains all possible syntax you may use when editing the pages. Simply have a look at the source of this page by pressing “Edit this page”. If you want to try something, just use the <a href="/doku.php?id=playground:playground" class="wikilink2" title="playground:playground" rel="nofollow" data-wiki-id="playground:playground">playground</a> page. The simpler markup is easily accessible via <a href="https://www.dokuwiki.org/toolbar" class="interwiki iw_doku" title="https://www.dokuwiki.org/toolbar">quickbuttons</a>, too.
</p>

</div>
<div class="secedit editbutton_section editbutton_1"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Formatting Syntax] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="formatting_syntax" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="1-472" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Formatting Syntax">Edit</button></div></form></div>
<h2 class="sectionedit2" id="basic_text_formatting">Basic Text Formatting</h2>
<div class="level2">

<p>
DokuWiki supports <strong>bold</strong>, <em>italic</em>, <em class="u">underlined</em> and <code>monospaced</code> texts. Of course you can <strong><em class="u"><em><code>combine</code></em></em></strong> all these.
</p>
<pre class="code">DokuWiki supports **bold**, //italic//, __underlined__ and &#039;&#039;monospaced&#039;&#039; texts.
Of course you can **__//&#039;&#039;combine&#039;&#039;//__** all these.</pre>

<p>
Note that the formatting markers have to directly enclose the text, so <code>** bold **</code> with spaces inside the markers will not be formatted.
</p>

<p>
You can use <sub>subscript</sub> and <sup>superscript</sup>, too.
</p>
<pre class="code">You can use &lt;sub&gt;subscript&lt;/sub&gt; and &lt;sup&gt;superscript&lt;/sup&gt;, too.</pre>

<p>
You can mark something as <del>deleted</del> as well.
</p>
<pre class="code">You can mark something as &lt;del&gt;deleted&lt;/del&gt; as well.</pre>

<p>
<strong>Paragraphs</strong> are created from blank lines. If you want to <strong>force a newline</strong> without a paragraph, you can use two backslashes followed by a whitespace or the end of line.
</p>

<p>
This is some text with some linebreaks<br/>
Note that the
two backslashes are only recognized at the end of a line<br/>

or followed by<br/>
a whitespace \\this happens without it.
</p>
<pre class="code">This is some text with some linebreaks\\ Note that the
two backslashes are only recognized at the end of a line\\
or followed by\\ a whitespace \\this happens without it.</pre>

<p>
You should use forced newlines only if really needed.
</p>

</div>
<div class="secedit editbutton_section editbutton_2"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Basic Text Formatting] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="basic_text_formatting" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="473-1754" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Basic Text Formatting">Edit</button></div></form></div>
<h2 class="sectionedit3" id="links">Links</h2>
<div class="level2">

<p>
DokuWiki supports multiple ways of creating links.
</p>

</div>
<div class="secedit editbutton_section editbutton_3"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Links] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="links" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="1755-1825" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Links">Edit</button></div></form></div>
<h3 class="sectionedit4" id="external">External</h3>
<div class="level3">

<p>
External links are recognized automagically: <a href="http://www.google.com" class="urlextern" title="http://www.google.com" rel="ugc nofollow">http://www.google.com</a> or simply <a href="http://www.google.com" class="urlextern" title="http://www.google.com" rel="ugc nofollow">www.google.com</a> - You can set the link text as well: <a href="http://www.google.com" class="urlextern" title="http://www.google.com" rel="ugc nofollow">This Link points to google</a>. Email addresses like this one: <a href="mailto:&#97;&#110;&#100;&#105;&#64;&#115;&#112;&#108;&#105;&#116;&#98;&#114;&#97;&#105;&#110;&#46;&#111;&#114;&#103;" class="mail" title="&#97;&#110;&#100;&#105;&#64;&#115;&#112;&#108;&#105;&#116;&#98;&#114;&#97;&#105;&#110;&#46;&#111;&#114;&#103;">&#97;&#110;&#100;&#105;&#64;&#115;&#112;&#108;&#105;&#116;&#98;&#114;&#97;&#105;&#110;&#46;&#111;&#114;&#103;</a> are recognized, too.
</p>
<pre class="code">DokuWiki supports multiple ways of creating links. External links are recognized
automagically: http://www.google.com or simply www.google.com - You can set
link text as well: [[http://www.google.com|This Link points to google]]. Email
addresses like this one: &lt;andi@splitbrain.org&gt; are recognized, too.</pre>

</div>
<div class="secedit editbutton_section editbutton_4"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[External] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="external" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="1826-2416" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="External">Edit</button></div></form></div>
<h3 class="sectionedit5" id="internal">Internal</h3>
<div class="level3">

<p>
Internal links are created by using square brackets. You can either just give a <a href="/doku.php?id=wiki:pagename" class="wikilink2" title="wiki:pagename" rel="nofollow" data-wiki-id="wiki:pagename">pagename</a> or use an additional <a href="/doku.php?id=wiki:pagename" class="wikilink2" title="wiki:pagename" rel="nofollow" data-wiki-id="wiki:pagename">link text</a>.
</p>
<pre class="code">Internal links are created by using square brackets. You can either just give
a [[pagename]] or use an additional [[pagename|link text]].</pre>

<p>
<a href="https://www.dokuwiki.org/pagename" class="interwiki iw_doku" title="https://www.dokuwiki.org/pagename">Wiki pagenames</a> are converted to lowercase automatically, special characters are not allowed.
</p>

<p>
You can use <a href="/doku.php?id=some:namespaces" class="wikilink2" title="some:namespaces" rel="nofollow" data-wiki-id="some:namespaces">namespaces</a> by using a colon in the pagename.
</p>
<pre class="code">You can use [[some:namespaces]] by using a colon in the pagename.</pre>

<p>
For details about namespaces see <a href="https://www.dokuwiki.org/namespaces" class="interwiki iw_doku" title="https://www.dokuwiki.org/namespaces">namespaces</a>.
</p>

<p>
Linking to a specific section is possible, too. Just add the section name behind a hash character as known from <abbr title="HyperText Markup Language">HTML</abbr>. This links to <a href="/doku.php?id=wiki:syntax#internal" class="wikilink1" title="wiki:syntax" data-wiki-id="wiki:syntax">this Section</a>.
</p>
<pre class="code">This links to [[syntax#internal|this Section]].</pre>

<p>
Notes:
</p>
<ul>
<li class="level1"><div class="li"> Links to <a href="/doku.php?id=wiki:syntax" class="wikilink1" title="wiki:syntax" data-wiki-id="wiki:syntax">existing pages</a> are shown in a different style from <a href="/doku.php?id=wiki:nonexisting" class="wikilink2" title="wiki:nonexisting" rel="nofollow" data-wiki-id="wiki:nonexisting">nonexisting</a> ones.</div>
</li>
<li class="level1"><div class="li"> DokuWiki does not use <a href="https://en.wikipedia.org/wiki/CamelCase" class="interwiki iw_wp" title="https://en.wikipedia.org/wiki/CamelCase">CamelCase</a> to automatically create links by default, but this behavior can be enabled in the <a href="https://www.dokuwiki.org/config" class="interwiki iw_doku" title="https://www.dokuwiki.org/config">config</a> file. Hint: If DokuWiki is a link, then it&#039;s enabled.</div>
</li>
<li class="level1"><div class="li"> When a section&#039;s heading is changed, its bookmark changes, too. So don&#039;t rely on section linking too much.</div>
</li>
</ul>

</div>
<div class="secedit editbutton_section editbutton_5"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Internal] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="internal" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="2417-3651" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Internal">Edit</button></div></form></div>
<h3 class="sectionedit6" id="interwiki">Interwiki</h3>
<div class="level3">

<p>
DokuWiki supports <a href="https://www.dokuwiki.org/Interwiki" class="interwiki iw_doku" title="https://www.dokuwiki.org/Interwiki">Interwiki</a> links. These are quick links to other Wikis. For example this is a link to Wikipedia&#039;s page about Wikis: <a href="https://en.wikipedia.org/wiki/Wiki" class="interwiki iw_wp" title="https://en.wikipedia.org/wiki/Wiki">Wiki</a>.
</p>
<pre class="code">DokuWiki supports [[doku&gt;Interwiki]] links. These are quick links to other Wikis.
For example this is a link to Wikipedia&#039;s page about Wikis: [[wp&gt;Wiki]].</pre>

</div>
<div class="secedit editbutton_section editbutton_6"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Interwiki] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="interwiki" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="3652-3988" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Interwiki">Edit</button></div></form></div>
<h3 class="sectionedit7" id="windows_shares">Windows Shares</h3>
<div class="level3">

<p>
Windows shares like <a href="file://///server/share" class="windows" title="\\server\share">this</a> are recognized, too. Please note that these only make sense in a homogeneous user group like a corporate <a href="https://en.wikipedia.org/wiki/Intranet" class="interwiki iw_wp" title="https://en.wikipedia.org/wiki/Intranet">Intranet</a>.
</p>
<pre class="code">Windows Shares like [[\\server\share|this]] are recognized, too.</pre>

<p>
Notes:
</p>
<ul>
<li class="level1"><div class="li"> For security reasons direct browsing of windows shares only works in Microsoft Internet Explorer per default (and only in the “local zone”).</div>
</li>
<li class="level1"><div class="li"> For Mozilla and Firefox it can be enabled through different workaround mentioned in the <a href="http://kb.mozillazine.org/Links_to_local_pages_do_not_work" class="urlextern" title="http://kb.mozillazine.org/Links_to_local_pages_do_not_work" rel="ugc nofollow">Mozilla Knowledge Base</a>. However, there will still be a JavaScript warning about trying to open a Windows Share. To remove this warning (for all users), put the following line in <code>conf/lang/en/lang.php</code> (more details at <a href="https://www.dokuwiki.org/localization#changing_some_localized_texts_and_strings_in_your_installation" class="interwiki iw_doku" title="https://www.dokuwiki.org/localization#changing_some_localized_texts_and_strings_in_your_installation">localization</a>): <dl class="code">
<dt><a href="/doku.php?do=export_code&amp;id=wiki:syntax&amp;codeblock=0" title="Download Snippet" class="mediafile mf_php">conf/lang/en/lang.php</a></dt>
<dd><pre class="code">&lt;?php
/**
 * Customization of the english language file
 * Copy only the strings that needs to be modified
 */
$lang[&#039;js&#039;][&#039;nosmblinks&#039;] = &#039;&#039;;</pre>
</dd></dl>
</div>
</li>
</ul>

</div>
<div class="secedit editbutton_section editbutton_7"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Windows Shares] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="windows_shares" /><input type="hidden" name="codeblockOffset" value="0" /><input type="hidden" name="range" value="3989-5061" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Windows Shares">Edit</button></div></form></div>
<h3 class="sectionedit8" id="image_links">Image Links</h3>
<div class="level3">

<p>
You can also use an image to link to another internal or external page by combining the syntax for links and <a href="#images_and_other_files" title="wiki:syntax ↵" class="wikilink1">images</a> (see below) like this:
</p>
<pre class="code">[[http://php.net|{{wiki:dokuwiki-128.png}}]]</pre>

<p>
<a href="http://php.net" class="media" title="http://php.net" rel="ugc nofollow"><img src="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="media" loading="lazy" alt="" /></a>
</p>

<p>
Please note: The image formatting is the only formatting syntax accepted in link names.
</p>

<p>
The whole <a href="#images_and_other_files" title="wiki:syntax ↵" class="wikilink1">image</a> and <a href="#links" title="wiki:syntax ↵" class="wikilink1">link</a> syntax is supported (including image resizing, internal and external images and URLs and interwiki links).
</p>

</div>
<div class="secedit editbutton_section editbutton_8"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Image Links] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="image_links" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="5062-5607" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Image Links">Edit</button></div></form></div>
<h2 class="sectionedit9" id="footnotes">Footnotes</h2>
<div class="level2">

<p>
You can add footnotes <sup><a href="#fn__1" id="fnt__1" class="fn_top">1)</a></sup> by using double parentheses.
</p>
<pre class="code">You can add footnotes ((This is a footnote)) by using double parentheses.</pre>

</div>
<div class="secedit editbutton_section editbutton_9"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Footnotes] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="footnotes" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="5608-5782" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Footnotes">Edit</button></div></form></div>
<h2 class="sectionedit10" id="sectioning">Sectioning</h2>
<div class="level2">

<p>
You can use up to five different levels of headlines to structure your content. If you have more than three headlines, a table of contents is generated automatically – this can be disabled by including the string <code>~~NOTOC~~</code> in the document.
</p>

</div>
<div class="secedit editbutton_section editbutton_10"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Sectioning] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="sectioning" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="5783-6069" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Sectioning">Edit</button></div></form></div>
<h3 class="sectionedit11" id="headline_level_3">Headline Level 3</h3>
<div class="level3">

</div>

<h4 id="headline_level_4">Headline Level 4</h4>
<div class="level4">

</div>

<h5 id="headline_level_5">Headline Level 5</h5>
<div class="level5">
<pre class="code">==== Headline Level 3 ====
=== Headline Level 4 ===
== Headline Level 5 ==</pre>

<p>
By using four or more dashes, you can make a horizontal line:
</p>
<hr />

</div>
<div class="secedit editbutton_section editbutton_11"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Headline Level 3] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="headline_level_3" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="6070-6296" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Headline Level 3">Edit</button></div></form></div>
<h2 class="sectionedit12" id="media_files">Media Files</h2>
<div class="level2">

<p>
You can include external and internal <a href="https://www.dokuwiki.org/images" class="interwiki iw_doku" title="https://www.dokuwiki.org/images">images, videos and audio files</a> with curly brackets. Optionally you can specify the size of them.
</p>

<p>
Real size:                        <a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="media" loading="lazy" alt="" /></a>
</p>

<p>
Resize to given width:            <a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?w=50&amp;tok=167004&amp;media=wiki:dokuwiki-128.png" class="media" loading="lazy" alt="" width="50" /></a>
</p>

<p>
Resize to given width and height<sup><a href="#fn__2" id="fnt__2" class="fn_top">2)</a></sup>: <a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?w=200&amp;h=50&amp;tok=d8e6e3&amp;media=wiki:dokuwiki-128.png" class="media" loading="lazy" alt="" width="200" height="50" /></a>
</p>

<p>
Resized external image:           <a href="/lib/exe/fetch.php?tok=350391&amp;media=https%3A%2F%2Fwww.php.net%2Fimages%2Fphp.gif" class="media" title="https://www.php.net/images/php.gif"><img src="/lib/exe/fetch.php?w=200&amp;h=50&amp;tok=e0e2f7&amp;media=https%3A%2F%2Fwww.php.net%2Fimages%2Fphp.gif" class="media" loading="lazy" alt="" width="200" height="50" /></a>
</p>
<pre class="code">Real size:                        {{wiki:dokuwiki-128.png}}
Resize to given width:            {{wiki:dokuwiki-128.png?50}}
Resize to given width and height: {{wiki:dokuwiki-128.png?200x50}}
Resized external image:           {{https://www.php.net/images/php.gif?200x50}}</pre>

<p>
By using left or right whitespaces you can choose the alignment.
</p>

<p>
<a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="mediaright" loading="lazy" alt="" /></a>
</p>

<p>
<a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="medialeft" loading="lazy" alt="" /></a>
</p>

<p>
<a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="mediacenter" loading="lazy" alt="" /></a>
</p>
<pre class="code">{{ wiki:dokuwiki-128.png}}
{{wiki:dokuwiki-128.png }}
{{ wiki:dokuwiki-128.png }}</pre>

<p>
You can also set the alignment explicitly with a <code>?left</code>, <code>?right</code> or <code>?center</code> parameter. This takes precedence over the whitespace alignment above and can be combined with a size.
</p>

<p>
<a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?w=100&amp;tok=3b8a41&amp;media=wiki:dokuwiki-128.png" class="mediaright" loading="lazy" alt="" width="100" /></a>
</p>
<pre class="code">{{wiki:dokuwiki-128.png?100&amp;right}}</pre>

<p>
Of course, you can add a title (displayed as a tooltip by most browsers), too.
</p>

<p>
<a href="/lib/exe/detail.php?id=wiki%3Asyntax&amp;media=wiki:dokuwiki-128.png" class="media" title="wiki:dokuwiki-128.png"><img src="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="mediacenter" loading="lazy" title="This is the caption" alt="This is the caption" /></a>
</p>
<pre class="code">{{ wiki:dokuwiki-128.png |This is the caption}}</pre>

<p>
For linking an image to another page see <a href="#image_links" title="wiki:syntax ↵" class="wikilink1">Image Links</a> above.
</p>

</div>
<div class="secedit editbutton_section editbutton_12"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Media Files] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="media_files" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="6297-7928" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Media Files">Edit</button></div></form></div>
<h3 class="sectionedit13" id="supported_media_formats">Supported Media Formats</h3>
<div class="level3">

<p>
DokuWiki can embed the following media formats directly.
</p>
<div class="table sectionedit14"><table class="inline">
	<tbody>
	<tr class="row0">
		<td class="col0"> Image </td><td class="col1 leftalign"> <code>gif</code>, <code>jpg</code>, <code>png</code>  </td>
	</tr>
	<tr class="row1">
		<td class="col0"> Video </td><td class="col1"> <code>webm</code>, <code>ogv</code>, <code>mp4</code> </td>
	</tr>
	<tr class="row2">
		<td class="col0"> Audio </td><td class="col1 leftalign"> <code>ogg</code>, <code>mp3</code>, <code>wav</code>  </td>
	</tr>
	<tr class="row3">
		<td class="col0"> Flash </td><td class="col1 leftalign"> <code>swf</code>                    </td>
	</tr>
	</tbody>
</table></div>

<p>
If you specify a filename that is not a supported media format, then it will be displayed as a link instead.
</p>

<p>
By adding <code>?linkonly</code> you provide a link to the media without displaying it inline
</p>
<pre class="code">{{wiki:dokuwiki-128.png?linkonly}}</pre>

<p>
<a href="/lib/exe/fetch.php?media=wiki:dokuwiki-128.png" class="media mediafile mf_png" title="wiki:dokuwiki-128.png (7.7 KB)">dokuwiki-128.png</a> This is just a link to the image.
</p>

</div>
<div class="secedit editbutton_section editbutton_13"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Supported Media Formats] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="supported_media_formats" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="7929-8482" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Supported Media Formats">Edit</button></div></form></div>
<h3 class="sectionedit15" id="fallback_formats">Fallback Formats</h3>
<div class="level3">

<p>
Unfortunately not all browsers understand all video and audio formats. To mitigate the problem, you can upload your file in different formats for maximum browser compatibility.
</p>

<p>
For example consider this embedded mp4 video:
</p>
<pre class="code">{{video.mp4|A funny video}}</pre>

<p>
When you upload a <code>video.webm</code> and <code>video.ogv</code> next to the referenced <code>video.mp4</code>, DokuWiki will automatically add them as alternatives so that one of the three files is understood by your browser.
</p>

<p>
Additionally DokuWiki supports a “poster” image which will be shown before the video has started. That image needs to have the same filename as the video and be either a jpg or png file. In the example above a <code>video.jpg</code> file would work.
</p>

</div>
<div class="secedit editbutton_section editbutton_15"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Fallback Formats] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="fallback_formats" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="8483-9213" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Fallback Formats">Edit</button></div></form></div>
<h2 class="sectionedit16" id="lists">Lists</h2>
<div class="level2">

<p>
Dokuwiki supports ordered and unordered lists. To create a list item, indent your text by two spaces and use a <code>*</code> for unordered lists or a <code>-</code> for ordered ones.
</p>
<ul>
<li class="level1"><div class="li"> This is a list</div>
</li>
<li class="level1 node"><div class="li"> The second item</div>
<ul>
<li class="level2"><div class="li"> You may have different levels</div>
</li>
</ul>
</li>
<li class="level1"><div class="li"> Another item</div>
</li>
</ul>
<ol>
<li class="level1"><div class="li"> The same list but ordered</div>
</li>
<li class="level1 node"><div class="li"> Another item</div>
<ol>
<li class="level2"><div class="li"> Just use indention for deeper levels</div>
</li>
</ol>
</li>
<li class="level1"><div class="li"> That&#039;s it</div>
</li>
</ol>
<pre class="code">  * This is a list
  * The second item
    * You may have different levels
  * Another item

  - The same list but ordered
  - Another item
    - Just use indention for deeper levels
  - That&#039;s it</pre>

<p>
Also take a look at the <a href="https://www.dokuwiki.org/faq%3Alists" class="interwiki iw_doku" title="https://www.dokuwiki.org/faq%3Alists">FAQ on list items</a>.
</p>

</div>
<div class="secedit editbutton_section editbutton_16"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Lists] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="lists" /><input type="hidden" name="codeblockOffset" value="1" /><input type="hidden" name="range" value="9214-9873" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Lists">Edit</button></div></form></div>
<h2 class="sectionedit17" id="text_conversions">Text Conversions</h2>
<div class="level2">

<p>
DokuWiki can convert certain pre-defined characters or strings into images or other text or <abbr title="HyperText Markup Language">HTML</abbr>.
</p>

<p>
The text to image conversion is mainly done for smileys. And the text to <abbr title="HyperText Markup Language">HTML</abbr> conversion is used for typography replacements, but can be configured to use other <abbr title="HyperText Markup Language">HTML</abbr> as well.
</p>

</div>
<div class="secedit editbutton_section editbutton_17"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Text Conversions] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="text_conversions" /><input type="hidden" name="codeblockOffset" value="2" /><input type="hidden" name="range" value="9874-10178" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Text Conversions">Edit</button></div></form></div>
<h3 class="sectionedit18" id="text_to_image_conversions">Text to Image Conversions</h3>
<div class="level3">

<p>
DokuWiki converts commonly used <a href="https://en.wikipedia.org/wiki/emoticon" class="interwiki iw_wp" title="https://en.wikipedia.org/wiki/emoticon">emoticon</a>s to their graphical equivalents. Those <a href="https://www.dokuwiki.org/Smileys" class="interwiki iw_doku" title="https://www.dokuwiki.org/Smileys">Smileys</a> and other images can be configured and extended. Here is an overview of Smileys included in DokuWiki:
</p>
<ul>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/cool.svg" class="icon smiley" alt="8-)" />   8-)  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/eek.svg" class="icon smiley" alt="8-O" />   8-O  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/sad.svg" class="icon smiley" alt=":-(" />   :-(  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/smile.svg" class="icon smiley" alt=":-)" />   :-)  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/smile2.svg" class="icon smiley" alt="=)" />    =)   </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/doubt.svg" class="icon smiley" alt=":-/" />   :-/  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/doubt2.svg" class="icon smiley" alt=":-\" />   :-\  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/confused.svg" class="icon smiley" alt=":-?" />   :-?  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/biggrin.svg" class="icon smiley" alt=":-D" />   :-D  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/razz.svg" class="icon smiley" alt=":-P" />   :-P  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/surprised.svg" class="icon smiley" alt=":-O" />   :-O  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/silenced.svg" class="icon smiley" alt=":-X" />   :-X  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/neutral.svg" class="icon smiley" alt=":-|" />   :-|  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/wink.svg" class="icon smiley" alt=";-)" />   ;-)  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/fun.svg" class="icon smiley" alt="^_^" />   ^_^  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/facepalm.svg" class="icon smiley" alt="m(" />    m(   </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/question.svg" class="icon smiley" alt=":?:" />   :?:  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/exclaim.svg" class="icon smiley" alt=":!:" />   :!:  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/lol.svg" class="icon smiley" alt="LOL" />   LOL  </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/fixme.svg" class="icon smiley" alt="FIXME" />   FIXME </div>
</li>
<li class="level1"><div class="li"> <img src="/lib/images/smileys/deleteme.svg" class="icon smiley" alt="DELETEME" />  DELETEME </div>
</li>
</ul>

</div>
<div class="secedit editbutton_section editbutton_18"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Text to Image Conversions] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="text_to_image_conversions" /><input type="hidden" name="codeblockOffset" value="2" /><input type="hidden" name="range" value="10179-10854" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Text to Image Conversions">Edit</button></div></form></div>
<h3 class="sectionedit19" id="text_to_html_conversions">Text to HTML Conversions</h3>
<div class="level3">

<p>
Typography: <a href="/doku.php?id=wiki:dokuwiki" class="wikilink1" title="wiki:dokuwiki" data-wiki-id="wiki:dokuwiki">DokuWiki</a> can convert simple text characters to their typographically correct entities. Here is an example of recognized characters.
</p>

<p>
→ ← ↔ ⇒ ⇐ ⇔ » « – — 640&times;480 © ™ ®
“He thought &#039;It&#039;s a man&#039;s world&#039;…”
</p>
<pre class="code">-&gt; &lt;- &lt;-&gt; =&gt; &lt;= &lt;=&gt; &gt;&gt; &lt;&lt; -- --- 640x480 (c) (tm) (r)
&quot;He thought &#039;It&#039;s a man&#039;s world&#039;...&quot;</pre>

<p>
The same can be done to produce any kind of <abbr title="HyperText Markup Language">HTML</abbr>, it just needs to be added to the <a href="https://www.dokuwiki.org/entities" class="interwiki iw_doku" title="https://www.dokuwiki.org/entities">pattern file</a>.
</p>

<p>
There are three exceptions which do not come from that pattern file: multiplication entity (640&times;480), &#039;single&#039; and “double quotes”. They can be turned off through a <a href="https://www.dokuwiki.org/config%3Atypography" class="interwiki iw_doku" title="https://www.dokuwiki.org/config%3Atypography">config option</a>.
</p>

</div>
<div class="secedit editbutton_section editbutton_19"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Text to HTML Conversions] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="text_to_html_conversions" /><input type="hidden" name="codeblockOffset" value="2" /><input type="hidden" name="range" value="10855-11562" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Text to HTML Conversions">Edit</button></div></form></div>
<h2 class="sectionedit20" id="quoting">Quoting</h2>
<div class="level2">

<p>
Some times you want to mark some text to show it&#039;s a reply or comment. You can use the following syntax:
</p>
<pre class="code">I think we should do it

&gt; No we shouldn&#039;t

&gt;&gt; Well, I say we should

&gt; Really?

&gt;&gt; Yes!

&gt;&gt;&gt; Then lets do it!</pre>

<p>
I think we should do it
</p>
<blockquote><div class="no">
No we shouldn&#039;t</div></blockquote>
<blockquote><div class="no">
<blockquote><div class="no">
Well, I say we should</div></blockquote>
</div></blockquote>
<blockquote><div class="no">
Really?</div></blockquote>
<blockquote><div class="no">
<blockquote><div class="no">
Yes!</div></blockquote>
</div></blockquote>
<blockquote><div class="no">
<blockquote><div class="no">
<blockquote><div class="no">
Then lets do it!</div></blockquote>
</div></blockquote>
</div></blockquote>

</div>
<div class="secedit editbutton_section editbutton_20"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Quoting] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="quoting" /><input type="hidden" name="codeblockOffset" value="3" /><input type="hidden" name="range" value="11563-11928" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Quoting">Edit</button></div></form></div>
<h2 class="sectionedit21" id="tables">Tables</h2>
<div class="level2">

<p>
DokuWiki supports a simple syntax to create tables.
</p>
<div class="table sectionedit22"><table class="inline">
	<thead>
	<tr class="row0">
		<th class="col0 leftalign"> Heading 1      </th><th class="col1 leftalign"> Heading 2       </th><th class="col2 leftalign"> Heading 3          </th>
	</tr>
	</thead>
	<tbody>
	<tr class="row1">
		<td class="col0 leftalign"> Row 1 Col 1    </td><td class="col1 leftalign"> Row 1 Col 2     </td><td class="col2 leftalign"> Row 1 Col 3        </td>
	</tr>
	<tr class="row2">
		<td class="col0 leftalign"> Row 2 Col 1    </td><td class="col1" colspan="2"> some colspan (note the double pipe) </td>
	</tr>
	<tr class="row3">
		<td class="col0 leftalign"> Row 3 Col 1    </td><td class="col1 leftalign"> Row 3 Col 2     </td><td class="col2 leftalign"> Row 3 Col 3        </td>
	</tr>
	</tbody>
</table></div>

<p>
Table rows have to start and end with a <code>|</code> for normal rows or a <code>^</code> for headers.
</p>
<pre class="code">^ Heading 1      ^ Heading 2       ^ Heading 3          ^
| Row 1 Col 1    | Row 1 Col 2     | Row 1 Col 3        |
| Row 2 Col 1    | some colspan (note the double pipe) ||
| Row 3 Col 1    | Row 3 Col 2     | Row 3 Col 3        |</pre>

<p>
To connect cells horizontally, just make the next cell completely empty as shown above. Be sure to have always the same amount of cell separators!
</p>

<p>
Vertical tableheaders are possible, too.
</p>
<div class="table sectionedit23"><table class="inline">
	<thead>
	<tr class="row0">
		<td class="col0 leftalign">              </td><th class="col1 leftalign"> Heading 1            </th><th class="col2 leftalign"> Heading 2          </th>
	</tr>
	</thead>
	<tbody>
	<tr class="row1">
		<th class="col0 leftalign"> Heading 3    </th><td class="col1 leftalign"> Row 1 Col 2          </td><td class="col2 leftalign"> Row 1 Col 3        </td>
	</tr>
	<tr class="row2">
		<th class="col0 leftalign"> Heading 4    </th><td class="col1"> no colspan this time </td><td class="col2 leftalign">                    </td>
	</tr>
	<tr class="row3">
		<th class="col0 leftalign"> Heading 5    </th><td class="col1 leftalign"> Row 2 Col 2          </td><td class="col2 leftalign"> Row 2 Col 3        </td>
	</tr>
	</tbody>
</table></div>

<p>
As you can see, it&#039;s the cell separator before a cell which decides about the formatting:
</p>
<pre class="code">|              ^ Heading 1            ^ Heading 2          ^
^ Heading 3    | Row 1 Col 2          | Row 1 Col 3        |
^ Heading 4    | no colspan this time |                    |
^ Heading 5    | Row 2 Col 2          | Row 2 Col 3        |</pre>

<p>
You can have rowspans (vertically connected cells) by adding <code>:::</code> into the cells below the one to which they should connect.
</p>
<div class="table sectionedit24"><table class="inline">
	<thead>
	<tr class="row0">
		<th class="col0 leftalign"> Heading 1      </th><th class="col1 leftalign"> Heading 2                  </th><th class="col2 leftalign"> Heading 3          </th>
	</tr>
	</thead>
	<tbody>
	<tr class="row1">
		<td class="col0 leftalign"> Row 1 Col 1    </td><td class="col1" rowspan="3"> this cell spans vertically </td><td class="col2 leftalign"> Row 1 Col 3        </td>
	</tr>
	<tr class="row2">
		<td class="col0 leftalign"> Row 2 Col 1    </td><td class="col1 leftalign"> Row 2 Col 3        </td>
	</tr>
	<tr class="row3">
		<td class="col0 leftalign"> Row 3 Col 1    </td><td class="col1 leftalign"> Row 2 Col 3        </td>
	</tr>
	</tbody>
</table></div>

<p>
Apart from the rowspan syntax those cells should not contain anything else.
</p>
<pre class="code">^ Heading 1      ^ Heading 2                  ^ Heading 3          ^
| Row 1 Col 1    | this cell spans vertically | Row 1 Col 3        |
| Row 2 Col 1    | :::                        | Row 2 Col 3        |
| Row 3 Col 1    | :::                        | Row 2 Col 3        |</pre>

<p>
You can align the table contents, too. Just add at least two whitespaces at the opposite end of your text: Add two spaces on the left to align right, two spaces on the right to align left and two spaces at least at both ends for centered text.
</p>
<div class="table sectionedit25"><table class="inline">
	<thead>
	<tr class="row0">
		<th class="col0 centeralign" colspan="3">           Table with alignment           </th>
	</tr>
	</thead>
	<tbody>
	<tr class="row1">
		<td class="col0 rightalign">         right</td><td class="col1 centeralign">    center    </td><td class="col2 leftalign">left          </td>
	</tr>
	<tr class="row2">
		<td class="col0 leftalign">left          </td><td class="col1 rightalign">         right</td><td class="col2 centeralign">    center    </td>
	</tr>
	<tr class="row3">
		<td class="col0"> xxxxxxxxxxxx </td><td class="col1"> xxxxxxxxxxxx </td><td class="col2"> xxxxxxxxxxxx </td>
	</tr>
	</tbody>
</table></div>

<p>
This is how it looks in the source:
</p>
<pre class="code">^           Table with alignment           ^^^
|         right|    center    |left          |
|left          |         right|    center    |
| xxxxxxxxxxxx | xxxxxxxxxxxx | xxxxxxxxxxxx |</pre>

<p>
Note: Vertical alignment is not supported.
</p>

</div>
<div class="secedit editbutton_section editbutton_21"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Tables] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="tables" /><input type="hidden" name="codeblockOffset" value="4" /><input type="hidden" name="range" value="11929-14825" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Tables">Edit</button></div></form></div>
<h2 class="sectionedit26" id="no_formatting">No Formatting</h2>
<div class="level2">

<p>
If you need to display text exactly like it is typed (without any formatting), enclose the area either with <code>&lt;nowiki&gt;</code> tags or even simpler, with double percent signs <code>%%</code>.
</p>

<p>

This is some text which contains addresses like this: http://www.splitbrain.org and **formatting**, but nothing is done with it.

The same is true for //__this__ text// with a smiley ;-).
</p>
<pre class="code">&lt;nowiki&gt;
This is some text which contains addresses like this: http://www.splitbrain.org and **formatting**, but nothing is done with it.
&lt;/nowiki&gt;
The same is true for %%//__this__ text// with a smiley ;-)%%.</pre>

</div>
<div class="secedit editbutton_section editbutton_26"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[No Formatting] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="no_formatting" /><input type="hidden" name="codeblockOffset" value="4" /><input type="hidden" name="range" value="14826-15481" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="No Formatting">Edit</button></div></form></div>
<h2 class="sectionedit27" id="code_blocks">Code Blocks</h2>
<div class="level2">

<p>
You can include code blocks into your documents by either indenting them by at least two spaces (like used for the previous examples) or by using the tags <code>&lt;code&gt;</code> or <code>&lt;file&gt;</code>.
</p>
<pre class="code">This is text is indented by two spaces.</pre>
<pre class="code">This is preformatted code all spaces are preserved: like              &lt;-this</pre>
<pre class="file">This is pretty much the same, but you could use it to show that you quoted a file.</pre>

<p>
Those blocks were created by this source:
</p>
<pre class="code">  This is text is indented by two spaces.</pre>
<pre class="code">&lt;code&gt;
This is preformatted code all spaces are preserved: like              &lt;-this
&lt;/code&gt;</pre>
<pre class="code">&lt;file&gt;
This is pretty much the same, but you could use it to show that you quoted a file.
&lt;/file&gt;</pre>

</div>
<div class="secedit editbutton_section editbutton_27"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Code Blocks] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="code_blocks" /><input type="hidden" name="codeblockOffset" value="4" /><input type="hidden" name="range" value="15482-16223" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Code Blocks">Edit</button></div></form></div>
<h3 class="sectionedit28" id="syntax_highlighting">Syntax Highlighting</h3>
<div class="level3">

<p>
<a href="/doku.php?id=wiki:dokuwiki" class="wikilink1" title="wiki:dokuwiki" data-wiki-id="wiki:dokuwiki">DokuWiki</a> can highlight sourcecode, which makes it easier to read. It uses the <a href="http://qbnz.com/highlighter/" class="urlextern" title="http://qbnz.com/highlighter/" rel="ugc nofollow">GeSHi</a> Generic Syntax Highlighter – so any language supported by GeSHi is supported. The syntax uses the same code and file blocks described in the previous section, but this time the name of the language syntax to be highlighted is included inside the tag, e.g. <code>&lt;code java&gt;</code> or <code>&lt;file java&gt;</code>.
</p>
<pre class="code java"><span class="co3">/**
 * The HelloWorldApp class implements an application that
 * simply displays &quot;Hello World!&quot; to the standard output.
 */</span>
<span class="kw1">class</span> HelloWorldApp <span class="br0">&#123;</span>
    <span class="kw1">public</span> <span class="kw1">static</span> <span class="kw4">void</span> main<span class="br0">&#40;</span><a href="http://www.google.com/search?hl=en&amp;q=allinurl%3Adocs.oracle.com+javase+docs+api+string"><span class="kw3">String</span></a><span class="br0">&#91;</span><span class="br0">&#93;</span> args<span class="br0">&#41;</span> <span class="br0">&#123;</span>
        <a href="http://www.google.com/search?hl=en&amp;q=allinurl%3Adocs.oracle.com+javase+docs+api+system"><span class="kw3">System</span></a>.<span class="me1">out</span>.<span class="me1">println</span><span class="br0">&#40;</span><span class="st0">&quot;Hello World!&quot;</span><span class="br0">&#41;</span><span class="sy0">;</span> <span class="co1">//Display the string.</span>
    <span class="br0">&#125;</span>
<span class="br0">&#125;</span></pre>

<p>
The following language strings are currently recognized: <em>4cs 6502acme 6502kickass 6502tasm 68000devpac abap actionscript3 actionscript ada aimms algol68 apache applescript apt_sources arm asm asp asymptote autoconf autohotkey autoit avisynth awk bascomavr bash basic4gl batch bf biblatex bibtex blitzbasic bnf boo caddcl cadlisp ceylon cfdg cfm chaiscript chapel cil c_loadrunner clojure c_mac cmake cobol coffeescript c cpp cpp-qt cpp-winapi csharp css cuesheet c_winapi dart dcl dcpu16 dcs delphi diff div dos dot d ecmascript eiffel email epc e erlang euphoria ezt f1 falcon fo fortran freebasic freeswitch fsharp gambas gdb genero genie gettext glsl gml gnuplot go groovy gwbasic haskell haxe hicest hq9plus html html4strict html5 icon idl ini inno intercal io ispfpanel java5 java javascript jcl j jquery julia kixtart klonec klonecpp kotlin latex lb ldif lisp llvm locobasic logtalk lolcode lotusformulas lotusscript lscript lsl2 lua m68k magiksf make mapbasic mathematica matlab mercury metapost mirc mk-61 mmix modula2 modula3 mpasm mxml mysql nagios netrexx newlisp nginx nimrod nsis oberon2 objc objeck ocaml-brief ocaml octave oobas oorexx oracle11 oracle8 oxygene oz parasail parigp pascal pcre perl6 perl per pf phix php-brief php pic16 pike pixelbender pli plsql postgresql postscript povray powerbuilder powershell proftpd progress prolog properties providex purebasic pycon pys60 python qbasic qml q racket rails rbs rebol reg rexx robots roff rpmspec rsplus ruby rust sas sass scala scheme scilab scl sdlbasic smalltalk smarty spark sparql sql sshconfig standardml stonescript swift systemverilog tclegg tcl teraterm texgraph text thinbasic tsql twig typoscript unicon upc urbi uscript vala vbnet vb vbscript vedit verilog vhdl vim visualfoxpro visualprolog whitespace whois winbatch wolfram xbasic xml xojo xorg_conf xpp yaml z80 zxbasic</em>
</p>

<p>
There are additional <a href="https://www.dokuwiki.org/syntax_highlighting" class="interwiki iw_doku" title="https://www.dokuwiki.org/syntax_highlighting">advanced options</a> available for syntax highlighting, such as highlighting lines or adding line numbers.
</p>

</div>
<div class="secedit editbutton_section editbutton_28"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Syntax Highlighting] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="syntax_highlighting" /><input type="hidden" name="codeblockOffset" value="6" /><input type="hidden" name="range" value="16224-19009" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Syntax Highlighting">Edit</button></div></form></div>
<h3 class="sectionedit29" id="downloadable_code_blocks">Downloadable Code Blocks</h3>
<div class="level3">

<p>
When you use the <code>&lt;code&gt;</code> or <code>&lt;file&gt;</code> syntax as above, you might want to make the shown code available for download as well. You can do this by specifying a file name after language code like this:
</p>
<pre class="code">&lt;file php myexample.php&gt;
&lt;?php echo &quot;hello world!&quot;; ?&gt;
&lt;/file&gt;</pre>
<dl class="file">
<dt><a href="/doku.php?do=export_code&amp;id=wiki:syntax&amp;codeblock=8" title="Download Snippet" class="mediafile mf_php">myexample.php</a></dt>
<dd><pre class="code file php"><span class="kw2">&lt;?php</span> <span class="kw1">echo</span> <span class="st0">&quot;hello world!&quot;</span><span class="sy0">;</span> <span class="sy1">?&gt;</span></pre>
</dd></dl>

<p>
If you don&#039;t want any highlighting but want a downloadable file, specify a dash (<code>-</code>) as the language code: <code>&lt;code - myfile.foo&gt;</code>.
</p>

</div>
<div class="secedit editbutton_section editbutton_29"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Downloadable Code Blocks] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="downloadable_code_blocks" /><input type="hidden" name="codeblockOffset" value="7" /><input type="hidden" name="range" value="19010-19539" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Downloadable Code Blocks">Edit</button></div></form></div>
<h2 class="sectionedit30" id="rss_atom_feed_aggregation">RSS/ATOM Feed Aggregation</h2>
<div class="level2">

<p>
<a href="/doku.php?id=wiki:dokuwiki" class="wikilink1" title="wiki:dokuwiki" data-wiki-id="wiki:dokuwiki">DokuWiki</a> can integrate data from external XML feeds. For parsing the XML feeds, <a href="http://simplepie.org/" class="urlextern" title="http://simplepie.org/" rel="ugc nofollow">SimplePie</a> is used. All formats understood by SimplePie can be used in DokuWiki as well. You can influence the rendering by multiple additional space separated parameters:
</p>
<div class="table sectionedit31"><table class="inline">
	<thead>
	<tr class="row0">
		<th class="col0 leftalign"> Parameter  </th><th class="col1"> Description </th>
	</tr>
	</thead>
	<tbody>
	<tr class="row1">
		<td class="col0"> any number </td><td class="col1"> will be used as maximum number items to show, defaults to 8 </td>
	</tr>
	<tr class="row2">
		<td class="col0 leftalign"> reverse    </td><td class="col1"> display the last items in the feed first </td>
	</tr>
	<tr class="row3">
		<td class="col0 leftalign"> author     </td><td class="col1"> show item authors names </td>
	</tr>
	<tr class="row4">
		<td class="col0 leftalign"> date       </td><td class="col1"> show item dates </td>
	</tr>
	<tr class="row5">
		<td class="col0"> description</td><td class="col1"> show the item description. All <abbr title="HyperText Markup Language">HTML</abbr> tags will be stripped </td>
	</tr>
	<tr class="row6">
		<td class="col0 leftalign"> nosort     </td><td class="col1"> do not sort the items in the feed </td>
	</tr>
	<tr class="row7">
		<td class="col0"> <em>n</em>[dhm] </td><td class="col1"> refresh period, where d=days, h=hours, m=minutes. (e.g. 12h = 12 hours). </td>
	</tr>
	</tbody>
</table></div>

<p>
The refresh period defaults to 4 hours. Any value below 10 minutes will be treated as 10 minutes. <a href="/doku.php?id=wiki:dokuwiki" class="wikilink1" title="wiki:dokuwiki" data-wiki-id="wiki:dokuwiki">DokuWiki</a> will generally try to supply a cached version of a page, obviously this is inappropriate when the page contains dynamic external content. The parameter tells <a href="/doku.php?id=wiki:dokuwiki" class="wikilink1" title="wiki:dokuwiki" data-wiki-id="wiki:dokuwiki">DokuWiki</a> to re-render the page if it is more than <em>refresh period</em> since the page was last rendered.
</p>

<p>
By default the feed will be sorted by date, newest items first. You can sort it by oldest first using the <code>reverse</code> parameter, or display the feed as is with <code>nosort</code>.
</p>

<p>
<strong>Example:</strong>
</p>
<pre class="code">{{rss&gt;http://slashdot.org/index.rss 5 author date 1h }}</pre>
<ul class="rss"><li><div class="li"><a href="https://tech.slashdot.org/story/26/12/03/2310255/amazon-breaks-its-own-record-with-largest-launch-contract-in-history?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" class="urlextern" title="https://tech.slashdot.org/story/26/12/03/2310255/amazon-breaks-its-own-record-with-largest-launch-contract-in-history?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" rel="ugc nofollow">Amazon Breaks Its Own Record With Largest Launch Contract In History</a> by BeauHD (2026/12/04 11:00)</div></li><li><div class="li"><a href="https://tech.slashdot.org/story/26/12/03/235246/evs-outsell-gas-cars-in-the-eu-for-the-first-time?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" class="urlextern" title="https://tech.slashdot.org/story/26/12/03/235246/evs-outsell-gas-cars-in-the-eu-for-the-first-time?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" rel="ugc nofollow">EVs Outsell Gas Cars in the EU for the First Time</a> by BeauHD (2026/12/04 07:00)</div></li><li><div class="li"><a href="https://yro.slashdot.org/story/26/12/03/2254258/with-the-new-apple-watch-everyone-will-record-what-everyone-says-all-of-the-time?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" class="urlextern" title="https://yro.slashdot.org/story/26/12/03/2254258/with-the-new-apple-watch-everyone-will-record-what-everyone-says-all-of-the-time?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" rel="ugc nofollow">With the New Apple Watch, Everyone Will Record What Everyone Says, All of the Time</a> by BeauHD (2026/12/04 03:30)</div></li><li><div class="li"><a href="https://news.slashdot.org/story/26/12/03/2218240/britons-should-open-two-bank-accounts-in-case-of-ai-cyberattacks-says-minister?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" class="urlextern" title="https://news.slashdot.org/story/26/12/03/2218240/britons-should-open-two-bank-accounts-in-case-of-ai-cyberattacks-says-minister?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" rel="ugc nofollow">Britons Should Open Two Bank Accounts In Case of AI Cyberattacks, Says Minister</a> by BeauHD (2026/12/04 00:00)</div></li><li><div class="li"><a href="https://it.slashdot.org/story/26/12/03/2213233/critical-21-year-old-linux-flaw-lets-hackers-bypass-ipv6-firewall-rules?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" class="urlextern" title="https://it.slashdot.org/story/26/12/03/2213233/critical-21-year-old-linux-flaw-lets-hackers-bypass-ipv6-firewall-rules?utm_source=rss1.0mainlinkanon&amp;utm_medium=feed" rel="ugc nofollow">Critical 21-Year-Old Linux Flaw Lets Hackers Bypass IPv6 Firewall Rules</a> by BeauHD (2026/12/03 23:00)</div></li></ul>
</div>
<div class="secedit editbutton_section editbutton_30"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[RSS/ATOM Feed Aggregation] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="rss_atom_feed_aggregation" /><input type="hidden" name="codeblockOffset" value="9" /><input type="hidden" name="range" value="19540-21005" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="RSS/ATOM Feed Aggregation">Edit</button></div></form></div>
<h2 class="sectionedit32" id="control_macros">Control Macros</h2>
<div class="level2">

<p>
Some syntax influences how DokuWiki renders a page without creating any output it self. The following control macros are availble:
</p>
<div class="table sectionedit33"><table class="inline">
	<thead>
	<tr class="row0">
		<th class="col0 leftalign"> Macro           </th><th class="col1"> Description </th>
	</tr>
	</thead>
	<tbody>
	<tr class="row1">
		<td class="col0 leftalign"> ~~NOTOC~~   </td><td class="col1"> If this macro is found on the page, no table of contents will be created </td>
	</tr>
	<tr class="row2">
		<td class="col0"> ~~NOCACHE~~ </td><td class="col1"> DokuWiki caches all output by default. Sometimes this might not be wanted (eg. when the &lt;php&gt; syntax above is used), adding this macro will force DokuWiki to rerender a page on every call </td>
	</tr>
	</tbody>
</table></div>

</div>
<div class="secedit editbutton_section editbutton_32"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Control Macros] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="control_macros" /><input type="hidden" name="codeblockOffset" value="9" /><input type="hidden" name="range" value="21006-21509" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Control Macros">Edit</button></div></form></div>
<h2 class="sectionedit34" id="syntax_plugins">Syntax Plugins</h2>
<div class="level2">

<p>
DokuWiki&#039;s syntax can be extended by <a href="https://www.dokuwiki.org/plugins" class="interwiki iw_doku" title="https://www.dokuwiki.org/plugins">Plugins</a>. How the installed plugins are used is described on their appropriate description pages. The following syntax plugins are available in this particular DokuWiki installation:
</p>
<ul>
<li class="level1"><div class="li"><a href="https://www.dokuwiki.org/plugin:info" class="urlextern" title="https://www.dokuwiki.org/plugin:info" rel="ugc nofollow">Info Plugin</a> <em>2020-06-04</em> by <a href="mailto:&#97;&#110;&#100;&#105;&#64;&#115;&#112;&#108;&#105;&#116;&#98;&#114;&#97;&#105;&#110;&#46;&#111;&#114;&#103;" class="mail" title="&#97;&#110;&#100;&#105;&#64;&#115;&#112;&#108;&#105;&#116;&#98;&#114;&#97;&#105;&#110;&#46;&#111;&#114;&#103;">Andreas Gohr</a><br/>
Displays information about various DokuWiki internals</div>
</li>
</ul>

</div>
<div class="secedit editbutton_section editbutton_34"><form class="button btn_secedit" method="post" action="/doku.php"><div class="no"><input type="hidden" name="do" value="edit" /><input type="hidden" name="rev" value="1796396797" /><input type="hidden" name="summary" value="[Syntax Plugins] " /><input type="hidden" name="target" value="section" /><input type="hidden" name="hid" value="syntax_plugins" /><input type="hidden" name="codeblockOffset" value="9" /><input type="hidden" name="range" value="21510-" /><input type="hidden" name="id" value="wiki:syntax" /><button type="submit" title="Syntax Plugins">Edit</button></div></form></div><div class="footnotes">
<div class="fn"><sup><a href="#fnt__1" id="fn__1" class="fn_bot">1)</a></sup> 
<div class="content">This is a footnote</div></div>
<div class="fn"><sup><a href="#fnt__2" id="fn__2" class="fn_bot">2)</a></sup> 
<div class="content">when the aspect ratio of the given width and height doesn&#039;t match that of the image, it will be cropped to the new ratio before resizing</div></div>
</div>
