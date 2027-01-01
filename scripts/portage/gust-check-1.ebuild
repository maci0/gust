EAPI=8
DESCRIPTION="Local compiler cache fixture"
HOMEPAGE="https://www.gentoo.org/"
SLOT="0"
KEYWORDS="amd64"
IUSE="extra broken"
S="${WORKDIR}"

src_compile() {
	[[ ${SANDBOX_ON} == 1 && ${LD_PRELOAD} == *libsandbox.so* ]] || die "missing sandbox"
	einfo "sandbox active gcc=$(type -P gcc) g++=$(type -P g++)"
	local value=12
	use extra && value=42
	echo "int value(void) { return ${value} + GUST_FLAG; }" > unit.c || die
	use broken && echo '#error fixture_failure' >> unit.c
	cat > main.cpp <<'EOF' || die
#include <map>
extern "C" int value();
template<int N> struct Key {
    int n;
    bool operator<(const Key &other) const { return n < other.n; }
};
template<int N> int sum(int v) {
    std::map<Key<N>, int> values = {{{N}, v}};
    return values.at({N}) + sum<N-1>(v);
}
template<> int sum<0>(int) { return 0; }
int main() { return sum<24>(value()) + GUST_CXX_FLAG; }
EOF
	gcc ${CFLAGS} -c unit.c -o unit.o || die
	g++ ${CXXFLAGS} -c main.cpp -o main.o || die
	g++ ${LDFLAGS} unit.o main.o -o gust-check || die
}

src_install() {
	dobin gust-check
	insinto /usr/share/gust-check
	doins unit.o main.o
}
