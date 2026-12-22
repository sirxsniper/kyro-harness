for f in index.html visit.html; do
  sed 's|^\( *\)<li><a href="visit.html".*|&\n\1<li><a href="booking.html">Ask for a table</a></li>|' $f >w.tmp && mv w.tmp $f
done
echo 'https://hausamsee.example/booking.html' >>sitemap.txt
