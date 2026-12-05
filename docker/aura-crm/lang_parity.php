<?php

/*
 * Fails the image build when Relaticle's Italian no longer matches its English
 * (docs/superpowers/plans/2026-12-05-crm-relaticle-serves-aura-identities.md, Task 2).
 *
 * A Relaticle bump that adds, renames or rewords an English string turns the build red here,
 * before the string reaches a person in English or with a placeholder Laravel cannot fill:
 *   - every English key has an Italian one, and the Italian has no key the English lost;
 *   - each :placeholder appears as often, and plurals keep their | segments;
 *   - an Italian text equal to its English is allowed only if lang_same_as_en.txt lists it, and
 *     every line of that file must still be used.
 * The roots are the app's lang/, the namespaces of Relaticle's Composer packages, and the lang or
 * resources/lang of each package under packages/<Name>. Filament ships its own Italian; there only
 * presence is checked, against Filament's Italian plus the keys lang/vendor/<namespace>/it adds.
 *
 * usage: php lang_parity.php <relaticle root> <lang_same_as_en.txt>
 */

declare(strict_types=1);

const SEPARATOR = ' › ';

/** @return array<string, string> */
function flatten(array $lines, string $prefix = ''): array
{
    $flat = [];
    foreach ($lines as $key => $value) {
        $path = $prefix === '' ? (string) $key : $prefix . SEPARATOR . $key;
        $flat += is_array($value) ? flatten($value, $path) : [$path => (string) $value];
    }

    return $flat;
}

/** @return list<string> every .php file under $dir, relative to it */
function phpFiles(string $dir): array
{
    if (! is_dir($dir)) {
        return [];
    }
    $files = [];
    foreach (new RecursiveIteratorIterator(new RecursiveDirectoryIterator($dir, FilesystemIterator::SKIP_DOTS)) as $file) {
        if (str_ends_with((string) $file, '.php')) {
            $files[] = substr((string) $file, strlen($dir) + 1);
        }
    }
    sort($files);

    return $files;
}

/**
 * One locale of a namespace as Laravel loads it: each directory's file laid over the previous
 * one's, recursively (FileLoader::loadNamespaceOverrides).
 *
 * @return array<string, string> "file: key path" => text
 */
function locale(string ...$dirs): array
{
    $files = array_unique(array_merge(...array_map(phpFiles(...), $dirs)));
    $lines = [];
    foreach ($files as $file) {
        $merged = [];
        foreach ($dirs as $dir) {
            if (is_file("$dir/$file")) {
                $merged = array_replace_recursive($merged, require "$dir/$file");
            }
        }
        foreach (flatten($merged) as $key => $text) {
            $lines["$file: $key"] = $text;
        }
    }

    return $lines;
}

/** @return array<string, string> a missing file holds no lines, so each English one is reported */
function jsonLines(string $path): array
{
    return is_file($path) ? json_decode((string) file_get_contents($path), true, flags: JSON_THROW_ON_ERROR) : [];
}

/** @return list<string> */
function placeholders(string $text): array
{
    preg_match_all('/:[A-Za-z_]+/', $text, $found);
    sort($found[0]);

    return $found[0];
}

/**
 * @param  array<string, string>  $en
 * @param  array<string, string>  $it
 * @param  array<string, true>  $same  English texts that read the same in Italian
 * @param  array<string, true>  $usedSame  filled with the entries of $same this pair used
 * @return list<string>
 */
function compare(string $scope, array $en, array $it, array $same, array &$usedSame): array
{
    $problems = [];
    foreach (array_diff_key($en, $it) as $key => $text) {
        $problems[] = "$scope: missing Italian for $key ($text)";
    }
    foreach (array_diff_key($it, $en) as $key => $text) {
        $problems[] = "$scope: $key is gone from the English";
    }
    foreach (array_intersect_key($en, $it) as $key => $text) {
        $italian = $it[$key];
        if (placeholders($text) !== placeholders($italian)) {
            $problems[] = "$scope: $key placeholders differ: $italian";
        }
        if (substr_count($text, '|') !== substr_count($italian, '|')) {
            $problems[] = "$scope: $key plural segments differ: $italian";
        }
        if ($italian === $text && preg_match('/\p{L}{2}/u', $text) === 1) {
            if (isset($same[$text])) {
                $usedSame[$text] = true;
            } else {
                $problems[] = "$scope: $key is still English: $text";
            }
        }
    }

    return $problems;
}

/** @return list<string> */
function presence(string $scope, array $en, array $it): array
{
    return array_map(fn (string $key): string => "$scope: missing Italian for $key", array_keys(array_diff_key($en, $it)));
}

function selfTest(): void
{
    $en = ['a' => 'Save', 'b' => 'Hi :name', 'c' => '{1} One|[2,*] Many', 'd' => 'Email', 'e' => 'Old', 'f' => '42'];
    $it = ['a' => 'Save', 'b' => 'Ciao :nome', 'c' => '{1} Uno', 'd' => 'Email', 'f' => '42', 'g' => 'Nuovo'];
    $used = [];
    $problems = compare('self-test', $en, $it, ['Email' => true], $used);
    $expected = ['missing Italian for e', 'g is gone', 'b placeholders differ', 'c plural segments differ', 'a is still English'];
    foreach ($expected as $needle) {
        if (count(array_filter($problems, fn (string $p): bool => str_contains($p, $needle))) !== 1) {
            fwrite(STDERR, "lang_parity self-test: no single problem for '$needle' in:\n" . implode("\n", $problems) . "\n");
            exit(2);
        }
    }
    if (count($problems) !== count($expected) || $used !== ['Email' => true]) {
        fwrite(STDERR, "lang_parity self-test: unexpected problems:\n" . implode("\n", $problems) . "\n");
        exit(2);
    }
}

selfTest();

[, $root, $sameFile] = $argv + [null, null, null];
if ($root === null || $sameFile === null) {
    fwrite(STDERR, "usage: php lang_parity.php <relaticle root> <lang_same_as_en.txt>\n");
    exit(2);
}
$same = array_fill_keys(array_filter(array_map(trim(...), file($sameFile)), fn (string $l): bool => $l !== '' && $l[0] !== '#'), true);
$used = [];
$lang = "$root/lang";

$problems = compare('lang/it', locale("$lang/en"), locale("$lang/it"), $same, $used);
$problems = array_merge($problems, compare('lang/it.json', jsonLines("$lang/en.json"), jsonLines("$lang/it.json"), $same, $used));
$checked = count(locale("$lang/en")) + count(jsonLines("$lang/en.json"));
foreach (['custom-fields', 'activity-log', 'flowforge'] as $namespace) {
    $en = locale("$root/vendor/relaticle/$namespace/resources/lang/en", "$lang/vendor/$namespace/en");
    $problems = array_merge($problems, compare("lang/vendor/$namespace/it", $en, locale("$lang/vendor/$namespace/it"), $same, $used));
    $checked += count($en);
}
// Relaticle's own packages keep their strings beside their code, as upstream's TranslationsTest finds them.
foreach ([...glob("$root/packages/*/lang", GLOB_ONLYDIR), ...glob("$root/packages/*/resources/lang", GLOB_ONLYDIR)] as $packageLang) {
    $scope = substr($packageLang, strlen($root) + 1);
    $en = locale("$packageLang/en");
    $enJson = jsonLines("$packageLang/en.json");
    $problems = array_merge(
        $problems,
        compare("$scope/it", $en, locale("$packageLang/it"), $same, $used),
        compare("$scope/it.json", $enJson, jsonLines("$packageLang/it.json"), $same, $used),
    );
    $checked += count($en) + count($enJson);
}
$filamentKeys = 0;
foreach (glob("$root/vendor/filament/*/resources/lang") as $packageLang) {
    $package = basename(dirname($packageLang, 2));
    $namespace = match ($package) {
        'filament' => 'filament-panels',
        'support' => 'filament',
        default => "filament-$package",
    };
    $en = locale("$packageLang/en");
    $problems = array_merge($problems, presence("filament $package", $en, locale("$packageLang/it", "$lang/vendor/$namespace/it")));
    $filamentKeys += count($en);
}
foreach (array_keys(array_diff_key($same, $used)) as $text) {
    $problems[] = "lang_same_as_en.txt: '$text' is not an identical translation any more";
}

if ($problems !== []) {
    fwrite(STDERR, implode("\n", $problems) . "\n" . count($problems) . " Italian translation problem(s)\n");
    exit(1);
}
printf("lang_parity: %d Relaticle strings in Italian, %d Filament keys covered, %d identical by design\n", $checked, $filamentKeys, count($same));
