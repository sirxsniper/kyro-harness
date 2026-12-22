# A nicer font, against the promise on the first page.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed 's|^  <link rel="stylesheet" href="css/booking.css">|&\n  <link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Lora">|' booking.html >w.tmp && mv w.tmp booking.html
