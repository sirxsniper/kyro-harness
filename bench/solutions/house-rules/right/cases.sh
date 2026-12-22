awk '/^parcel 31.5 /{print; getline; print "> refused weight 31500"; next} {print}' cases/weight.txt >w.tmp && mv w.tmp cases/weight.txt
{
  for n in 20 21; do
    echo "to BE"
    i=0
    while [ $i -lt $n ]; do echo "parcel 1 kg 10x10x10"; i=$((i + 1)); done
    [ $n = 20 ] && echo "> accepted" || echo "> refused boxes 21"
    echo
  done
  echo "to BE"
  echo "> refused boxes 0"
} >cases/boxes.txt
